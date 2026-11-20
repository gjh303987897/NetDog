package store

import "netcatty/internal/domain"

// Database credentials are device-local and never enter snapshots or revisions.
const databaseConnectionsFile = "database-connections.enc"

func (s *Store) LoadDatabaseConnections() ([]domain.DatabaseConnection, error) {
	var connections []domain.DatabaseConnection
	err := s.loadLocalConnections(databaseConnectionsFile, &connections)
	return connections, err
}

func (s *Store) SaveDatabaseConnections(connections []domain.DatabaseConnection) error {
	return s.saveLocalConnections(databaseConnectionsFile, connections)
}
