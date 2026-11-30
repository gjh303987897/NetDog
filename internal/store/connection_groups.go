package store

import "netdog/internal/domain"

const connectionGroupsFile = "connection-groups.enc"

func (s *Store) LoadConnectionGroups() (domain.ConnectionGroups, error) {
	var groups domain.ConnectionGroups
	err := s.loadLocalConnections(connectionGroupsFile, &groups)
	return groups, err
}

func (s *Store) SaveConnectionGroups(groups domain.ConnectionGroups) error {
	return s.saveLocalConnections(connectionGroupsFile, groups)
}
