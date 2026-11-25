package domain

import (
	"errors"
	"slices"
)

var (
	ErrJumpHostMissing  = errors.New("The selected jump host no longer exists.")
	ErrJumpHostCycle    = errors.New("Jump host connections cannot form a cycle.")
	ErrJumpHostProtocol = errors.New("Jump host connections must use SSH.")
)

// SSHJumpRoute resolves only the SSH hops for a non-SSH connection.
func SSHJumpRoute(id string, hosts []Host) ([]Host, error) {
	for _, host := range hosts {
		if host.ID == id {
			return SSHRoute(host, hosts)
		}
	}
	return nil, ErrJumpHostMissing
}

// SSHRoute resolves a saved-host chain, ordered from the outermost jump to the
// target. The supplied target overrides its saved version when editing a host.
// Missing references are errors: a broken route must never fall back to direct.
func SSHRoute(target Host, hosts []Host) ([]Host, error) {
	byID := make(map[string]Host, len(hosts)+1)
	for _, host := range hosts {
		byID[host.ID] = host
	}
	if target.ID != "" {
		byID[target.ID] = target
	}
	seen := make(map[string]bool)
	var route []Host
	host := target
	for {
		host = NormalizeHost(host)
		if host.Protocol != ProtocolSSH {
			return nil, ErrJumpHostProtocol
		}
		if seen[host.ID] {
			return nil, ErrJumpHostCycle
		}
		seen[host.ID] = true
		route = append(route, host)
		if host.JumpHostID == "" {
			break
		}
		var found bool
		host, found = byID[host.JumpHostID]
		if !found {
			return nil, ErrJumpHostMissing
		}
	}
	slices.Reverse(route)
	return route, nil
}
