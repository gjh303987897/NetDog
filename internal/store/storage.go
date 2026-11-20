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
	var connections []domain.StorageConnection
	err := s.loadLocalConnections("storage-connections.enc", &connections)
	return connections, err
}

func (s *Store) SaveStorageConnections(connections []domain.StorageConnection) error {
	return s.saveLocalConnections("storage-connections.enc", connections)
}

func (s *Store) loadLocalConnections(name string, connections any) error {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(data), encryptedPrefix) {
		return errors.New("unrecognized storage connections file")
	}
	plaintext, err := s.decryptSecret(string(data))
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(plaintext), connections); err != nil {
		return errors.New("invalid storage connections file")
	}
	return nil
}

func (s *Store) saveLocalConnections(name string, connections any) error {
	data, err := json.Marshal(connections)
	if err != nil {
		return err
	}
	sealed, err := s.encryptSecret(string(data))
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(s.path), name)
	temp, err := os.CreateTemp(filepath.Dir(path), "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(sealed)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("write connections: %w", err)
	}
	return os.Rename(temp.Name(), path)
}

func (s *Store) storageConnectionsPath() string {
	return filepath.Join(filepath.Dir(s.path), "storage-connections.enc")
}
