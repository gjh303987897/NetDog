package store

import "netdog/internal/domain"

// Proxmox credentials use the same encrypted, device-local storage as database
// connections. They do not enter vault exports, revisions, or sync snapshots.
const proxmoxConnectionsFile = "proxmox-connections.enc"

func (s *Store) LoadProxmoxConnections() ([]domain.ProxmoxConnection, error) {
	var connections []domain.ProxmoxConnection
	err := s.loadLocalConnections(proxmoxConnectionsFile, &connections)
	return connections, err
}

func (s *Store) SaveProxmoxConnections(connections []domain.ProxmoxConnection) error {
	return s.saveLocalConnections(proxmoxConnectionsFile, connections)
}
