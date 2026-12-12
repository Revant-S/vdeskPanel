package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vault/internal/api"
	"vault/internal/crypto"
	"vault/internal/drive"
	"vault/internal/drive/drivefake"
	"vault/internal/vaultlayout"
)

// cableTransport is a network that can be unplugged.
type cableTransport struct {
	base      http.RoundTripper
	unplugged atomic.Bool
}

func (c *cableTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if c.unplugged.Load() {
		return nil, errors.New("network is unreachable")
	}
	return c.base.RoundTrip(r)
}

func createWithNotes(t *testing.T, fake *drivefake.Server) (*Daemon, *cableTransport) {
	t.Helper()
	d := newTestDaemon(t, fake, "amber")
	cable := &cableTransport{base: fake.HTTPClient().Transport}
	d.Drive.(*EndpointConnector).HTTPClient = &http.Client{Transport: cable}
	signIn(t, d)
	if err := d.CreateVault(context.Background(), []byte("correct horse battery"), "amber"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.config.MountPoint, "notes.txt"), []byte("before the lock"), 0o644); err != nil {
		t.Fatal(err)
	}
	syncUntilBackedUp(t, d)
	return d, cable
}

func TestUnlockMountsWhileDriveIsUnreachable(t *testing.T) {
	ctx := context.Background()
	d, cable := createWithNotes(t, drivefake.New())
	if err := d.Lock(ctx); err != nil {
		t.Fatal(err)
	}
	cable.unplugged.Store(true)
	if err := d.Unlock(ctx, []byte("correct horse battery")); err != nil {
		t.Fatalf("unlock offline: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(d.config.MountPoint, "notes.txt")); err != nil || string(data) != "before the lock" {
		t.Fatalf("read offline %q, %v", data, err)
	}
	if err := os.WriteFile(filepath.Join(d.config.MountPoint, "later.txt"), []byte("written offline"), 0o644); err != nil {
		t.Fatal(err)
	}
	cable.unplugged.Store(false)
	syncUntilBackedUp(t, d)
}

func TestUnlockLocksWhenDriveHoldsAnotherVault(t *testing.T) {
	ctx := context.Background()
	fake := drivefake.New()
	d, _ := createWithNotes(t, fake)
	session, _ := d.currentSession()
	replaceRemoteHeader(t, session.client, session.folders.Vault)
	if err := d.Lock(ctx); err != nil {
		t.Fatal(err)
	}
	seen := len(fake.Requests())
	if err := d.Unlock(ctx, []byte("correct horse battery")); err != nil {
		t.Fatalf("unlock mounts before the check: %v", err)
	}
	var status api.Status
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if status, _ = d.Status(ctx); status.State == api.StateLocked {
			break
		}
	}
	if status.State != api.StateLocked || !strings.Contains(status.Message, "not the one this device belongs to") {
		t.Fatalf("status after a mismatched header = %+v", status)
	}
	for _, request := range fake.Requests()[seen:] {
		if request.Method != http.MethodGet {
			t.Fatalf("wrote to Drive before the vault check passed: %+v", request)
		}
	}
}

func TestUnlockReadsFolderIDsFromTheIndex(t *testing.T) {
	ctx := context.Background()
	fake := drivefake.New()
	d, _ := createWithNotes(t, fake)
	if err := d.Lock(ctx); err != nil {
		t.Fatal(err)
	}
	seen := len(fake.Requests())
	if err := d.Unlock(ctx, []byte("correct horse battery")); err != nil {
		t.Fatal(err)
	}
	session, _ := d.currentSession()
	if !session.waitChecked(ctx) {
		t.Fatal("vault check never passed")
	}
	lists := 0
	for _, request := range fake.Requests()[seen:] {
		if request.Kind == drivefake.KindList {
			lists++
		}
	}
	// One listing finds the header; the sync workers may list too, but the five folder
	// lookups and the device log lookup must be gone.
	if lists > 3 {
		t.Fatalf("unlock listed Drive %d times", lists)
	}
}

func replaceRemoteHeader(t *testing.T, client *drive.Client, vaultFolderID string) {
	t.Helper()
	ctx := context.Background()
	files, err := client.ListChildren(ctx, vaultFolderID)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name == vaultlayout.HeaderFileName {
			if err := client.Delete(ctx, file.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	other, keyring, err := crypto.CreateVault([]byte("another vault entirely"), crypto.KDFParams{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyring.Destroy()
	data, err := crypto.MarshalVaultHeader(other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CreateSmallFile(ctx, drive.NewFile{Name: vaultlayout.HeaderFileName, ParentID: vaultFolderID},
		bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
}

// An edit made right after unlock, before catch-up, starts from a stale copy. Neither
// version may be lost: the newer one wins and the other is kept in the trash.
func TestEditBeforeCatchUpKeepsBothVersions(t *testing.T) {
	ctx := context.Background()
	fake := drivefake.New()
	a, _ := createWithNotes(t, fake)
	b := newTestDaemon(t, fake, "birch")
	cable := &cableTransport{base: fake.HTTPClient().Transport}
	b.Drive.(*EndpointConnector).HTTPClient = &http.Client{Transport: cable}
	signIn(t, b)
	if err := b.JoinVault(ctx, []byte("correct horse battery"), "birch", api.JoinRestoreEverything); err != nil {
		t.Fatal(err)
	}
	waitForState(t, b, "/notes.txt", api.FileLocal)
	if err := b.Lock(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.config.MountPoint, "notes.txt"), []byte("from amber"), 0o644); err != nil {
		t.Fatal(err)
	}
	syncUntilBackedUp(t, a)

	cable.unplugged.Store(true)
	if err := b.Unlock(ctx, []byte("correct horse battery")); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(b.config.MountPoint, "notes.txt")
	if data, _ := os.ReadFile(stale); string(data) != "before the lock" {
		t.Fatalf("B before catch-up read %q", data)
	}
	if err := os.WriteFile(stale, []byte("from birch"), 0o644); err != nil {
		t.Fatal(err)
	}
	cable.unplugged.Store(false)
	syncUntilBackedUp(t, b)

	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		a.SyncNow(ctx)
		b.SyncNow(ctx)
		readA, _ := os.ReadFile(filepath.Join(a.config.MountPoint, "notes.txt"))
		readB, _ := os.ReadFile(stale)
		if string(readA) == "from birch" && string(readB) == "from birch" && trashHolds(t, a, "/notes.txt") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("A read %q, B read %q; A's version in trash: %v", readA, readB, trashHolds(t, a, "/notes.txt"))
		}
	}
}

func trashHolds(t *testing.T, d *Daemon, originalPath string) bool {
	t.Helper()
	items, err := d.Trash(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.OriginalPath == originalPath {
			return true
		}
	}
	return false
}
