package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"vault/internal/drive/drivefake"
)

// revokedSource answers like Google does once a refresh token is expired or revoked.
type revokedSource struct{}

func (revokedSource) Token() (*oauth2.Token, error) {
	return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant"}
}

// mountWithRevokedSignIn creates a vault, then has Google reject its sign-in while a change
// waits to upload.
func mountWithRevokedSignIn(t *testing.T) *Daemon {
	t.Helper()
	ctx := context.Background()
	d := newTestDaemon(t, drivefake.New(), "amber")
	signIn(t, d)
	if err := d.CreateVault(ctx, []byte("correct horse battery"), "amber"); err != nil {
		t.Fatal(err)
	}
	session, _ := d.currentSession()
	session.tokens.Switch(revokedSource{})
	if err := os.WriteFile(filepath.Join(d.config.MountPoint, "notes.txt"), []byte("written after the revoke"), 0o644); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		d.SyncNow(ctx)
		if status, _ := d.Status(ctx); status.SignInRejected && status.NotBackedUpFiles == 1 {
			return d
		}
	}
	status, _ := d.Status(ctx)
	t.Fatalf("status never showed the rejected sign-in: %+v", status)
	return nil
}

func TestSignInWhileMountedReplacesARejectedOne(t *testing.T) {
	d := mountWithRevokedSignIn(t)
	if _, err := d.BeginSignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		d.SyncNow(ctx)
		if status, _ := d.Status(ctx); !status.SignInRejected && status.NotBackedUpFiles == 0 {
			return
		}
	}
	status, _ := d.Status(ctx)
	t.Fatalf("the new sign-in was not used: %+v", status)
}

func TestLockIsQuickWhenTheSignInIsRejected(t *testing.T) {
	d := mountWithRevokedSignIn(t)
	d.config.LockFlushTimeout.Duration = 10 * time.Second
	start := time.Now()
	if err := d.Lock(context.Background()); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("lock took %s waiting on uploads that cannot happen", elapsed)
	}
}
