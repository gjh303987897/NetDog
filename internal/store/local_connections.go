package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (s *Store) loadLocalConnections(name string, connections any) error {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !nativeCiphertext(string(data)) {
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
	return replacePrivateFile(filepath.Join(filepath.Dir(s.path), name), []byte(sealed))
}

func replacePrivateFile(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return os.Rename(temp.Name(), path)
}
