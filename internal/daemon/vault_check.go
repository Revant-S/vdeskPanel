package daemon

import (
	"bytes"
	"context"
	"errors"
	"time"

	"vault/internal/crypto"
	"vault/internal/drive"
)

const (
	vaultCheckTimeout  = 30 * time.Second
	vaultCheckMaxRetry = time.Minute
)

// checkVault compares the vault header on Drive with this device's, after the vault is
// already mounted. A match lets sync start. A vault Drive no longer agrees with is locked
// again; while Drive cannot answer, it keeps trying.
func (s *session) checkVault(ctx context.Context, local crypto.VaultHeader) {
	for wait := time.Second; ; wait = min(2*wait, vaultCheckMaxRetry) {
		refusal, err := s.compareHeader(ctx, local)
		switch {
		case refusal != "":
			s.daemon.refuseSession(s, refusal)
			return
		case err == nil:
			close(s.checked)
			return
		}
		if ctx.Err() != nil {
			return
		}
		s.daemon.Logger.Warn("could not check the vault header on Drive", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// compareHeader returns a refusal when Drive answered and the vault there is not this one,
// and an error when Drive could not answer.
func (s *session) compareHeader(ctx context.Context, local crypto.VaultHeader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, vaultCheckTimeout)
	defer cancel()
	remote, err := remoteHeaderIn(ctx, s.client, s.folders.Vault)
	switch {
	case errors.Is(err, crypto.ErrUnsupportedFormat):
		return "the vault on Drive uses a newer format; update vault", nil
	case errors.Is(err, errNoRemoteHeader), errors.Is(err, drive.ErrNotFound):
		return "this Google account cannot see the vault on Drive; check the account with vault signin", nil
	case err != nil:
		return "", err
	case remote.VaultID != local.VaultID || !bytes.Equal(remote.WrappedMasterKey, local.WrappedMasterKey):
		return "the vault on Drive is not the one this device belongs to", nil
	}
	return "", nil
}

// refuseSession locks a session that must not sync, and says why in the status and a
// desktop notification. It runs apart from the session's workers, which the lock stops.
func (d *Daemon) refuseSession(s *session, reason string) {
	d.Logger.Error("locked the vault", "reason", reason)
	go func() {
		if current, err := d.currentSession(); err != nil || current != s {
			return
		}
		if err := d.lock(context.Background(), reason); err != nil {
			d.Logger.Error("lock a refused vault", "err", err)
		}
		if d.Notifier != nil {
			if err := d.Notifier.Notify(context.Background(), "Vault locked", reason); err != nil {
				d.Logger.Debug("desktop notification", "err", err)
			}
		}
	}()
}
