package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (s *Store) loadLocalConnections(name string, connections any) error {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(data), encryptedPrefix) {
		return errors.New("unrecognized connections file")
	}
	plaintext, err := s.decryptSecret(string(data))
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(plaintext), connections); err != nil {
		return errors.New("invalid connections file")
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
