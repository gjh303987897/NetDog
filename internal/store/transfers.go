package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"netcatty/internal/domain"
)

// Transfer tasks are local to the device. They have neither credentials nor
// any place in the portable vault or its sync revisions.
func (s *Store) LoadTransfers() ([]domain.Transfer, error) {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), "sftp-transfers.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tasks []domain.Transfer
	if err := json.Unmarshal(data, &tasks); err != nil {
		return nil, fmt.Errorf("read SFTP tasks: %w", err)
	}
	return tasks, nil
}

func (s *Store) SaveTransfers(tasks []domain.Transfer) error {
	data, err := json.Marshal(tasks)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	file, err := os.CreateTemp(dir, ".sftp-tasks-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "sftp-transfers.json"))
}
