package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"vault/internal/api"
)

type mountedDaemon struct {
	api.Service
	unlocked bool
}

func (m *mountedDaemon) Status(context.Context) (api.Status, error) {
	return api.Status{State: api.StateMounted, MountPoint: "/home/u/Vault"}, nil
}

func (m *mountedDaemon) Unlock(context.Context, []byte) error {
	m.unlocked = true
	return nil
}

func TestUnlockWhenMountedAsksForNothing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	listener, err := api.Listen(filepath.Join(home, "daemon.sock"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := &mountedDaemon{}
	server := api.NewServer(daemon, slog.New(slog.NewTextHandler(io.Discard, nil)))
	go server.Serve(listener)
	t.Cleanup(func() { server.Shutdown(context.Background()) })

	var out bytes.Buffer
	root := newRootCommand(&cli{stdin: bufio.NewReader(strings.NewReader(""))})
	root.SetOut(&out)
	root.SetArgs([]string{"--home", home, "unlock"})
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if daemon.unlocked || strings.Contains(out.String(), "password") || !strings.Contains(out.String(), "Already unlocked") {
		t.Fatalf("unlock sent %v, printed %q", daemon.unlocked, out.String())
	}
}

func TestDaemonErrorsPrintOnceWithoutTheirCode(t *testing.T) {
	err := &api.ResponseError{Code: api.CodeInvalidRequest, Message: "api: invalid request: the vault is locked"}
	if got := describe(err); got != "the vault is locked" {
		t.Fatalf("got %q", got)
	}
}
