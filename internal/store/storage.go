package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"netcatty/internal/domain"
)

// Storage connections stay device-local, outside the sync snapshot and revisions.
func (s *Store) LoadStorageConnections() ([]domain.StorageConnection, error) {
	data, err := os.ReadFile(s.storageConnectionsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(string(data), encryptedPrefix) {
		return nil, errors.New("unrecognized storage connections file")
	}
	plaintext, err := s.decryptSecret(string(data))
	if err != nil {
		return nil, err
	}
	var connections []domain.StorageConnection
	if err := json.Unmarshal([]byte(plaintext), &connections); err != nil {
		return nil, errors.New("invalid storage connections file")
	}
	return connections, nil
}

func (s *Store) SaveStorageConnections(connections []domain.StorageConnection) error {
	data, err := json.Marshal(connections)
	if err != nil {
		return err
	}
	sealed, err := s.encryptSecret(string(data))
	if err != nil {
		return err
	}
	path := s.storageConnectionsPath()
	temp, err := os.CreateTemp(filepath.Dir(path), ".storage-connections-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(sealed)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("write storage connections: %w", err)
	}
	return os.Rename(temp.Name(), path)
}

func (s *Store) storageConnectionsPath() string {
	return filepath.Join(filepath.Dir(s.path), "storage-connections.enc")
}
