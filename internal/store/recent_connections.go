package store

import "netdog/internal/domain"

const recentConnectionsFile = "recent-connections.enc"

func (s *Store) LoadRecentConnections() (domain.RecentConnections, error) {
	var history domain.RecentConnections
	if err := s.loadLocalConnections(recentConnectionsFile, &history); err != nil {
		return nil, err
	}
	return history[:min(len(history), domain.RecentConnectionLimit)], nil
}

func (s *Store) SaveRecentConnections(history domain.RecentConnections) error {
	return s.saveLocalConnections(recentConnectionsFile, history)
}
