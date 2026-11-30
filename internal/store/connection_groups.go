package store

import (
	"encoding/json"
	"fmt"

	"netdog/internal/domain"
)

const connectionGroupsFile = "connection-groups.enc"

type connectionGroupFile struct {
	Version int `json:"version"`
	domain.ConnectionGroupState
}

func (f *connectionGroupFile) UnmarshalJSON(data []byte) error {
	// Old files contain only the membership map. New files put it alongside
	// the layout so renaming updates both atomically.
	type versionedFile connectionGroupFile
	var decoded versionedFile
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	switch decoded.Version {
	case 0:
		return json.Unmarshal(data, &f.ConnectionGroups)
	case 1:
		*f = connectionGroupFile(decoded)
		return nil
	default:
		return fmt.Errorf("unsupported connection group file version %d", decoded.Version)
	}
}

func (s *Store) LoadConnectionGroups() (domain.ConnectionGroupState, error) {
	var file connectionGroupFile
	if err := s.loadLocalConnections(connectionGroupsFile, &file); err != nil {
		return domain.ConnectionGroupState{}, err
	}
	return file.ConnectionGroupState, nil
}

func (s *Store) SaveConnectionGroups(groups domain.ConnectionGroupState) error {
	return s.saveLocalConnections(connectionGroupsFile, connectionGroupFile{Version: 1, ConnectionGroupState: groups})
}
