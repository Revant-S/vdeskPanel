package daemon

import (
	"context"
	"encoding/json"

	"vault/internal/index"
	"vault/internal/vaultlayout"
)

const driveFoldersKey = "drive-folders"

// driveFolders are the Drive folder IDs a session uses. They never change once created, so
// unlock reads them from the index instead of looking each one up on Drive.
type driveFolders struct {
	vaultlayout.Folders
	DeviceLog string
}

func (s *session) openFolders(ctx context.Context) error {
	var stored driveFolders
	found := false
	err := s.index.View(ctx, func(tx *index.Tx) error {
		data, ok, err := tx.KV(driveFoldersKey)
		if err != nil || !ok {
			return err
		}
		found = true
		return json.Unmarshal(data, &stored)
	})
	if err != nil {
		return err
	}
	if !found {
		if stored, err = s.findFolders(ctx); err != nil {
			return err
		}
	}
	s.folders, s.logFolder = stored.Folders, stored.DeviceLog
	return nil
}

func (s *session) findFolders(ctx context.Context) (driveFolders, error) {
	folders, err := vaultlayout.EnsureFolders(ctx, s.client)
	if err != nil {
		return driveFolders{}, err
	}
	logFolder, err := vaultlayout.EnsureDeviceLogFolder(ctx, s.client, folders, s.daemon.device)
	if err != nil {
		return driveFolders{}, err
	}
	found := driveFolders{Folders: folders, DeviceLog: logFolder}
	data, err := json.Marshal(found)
	if err != nil {
		return driveFolders{}, err
	}
	return found, s.index.Update(ctx, func(tx *index.Tx) error { return tx.SetKV(driveFoldersKey, data) })
}
