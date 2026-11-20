package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// SSHConfigEntry is a connection preview. Route is ordered from the first
// jump to the destination.
type SSHConfigEntry struct {
	Alias string
	Route []SSHConfigHop
	Issue string
}

type SSHConfigHop struct {
	Host Host
	// Identity paths are advisory and stay outside the vault.
	IdentityFiles []string
}

// MergeSSHConfig appends selected routes, sharing matching hops and preserving
// existing records and credentials. The caller saves the result in one write.
func MergeSSHConfig(existing []Host, entries []SSHConfigEntry) ([]Host, int) {
	type connection struct {
		Label, Hostname, Username, Jump string
		Port                            int
	}
	key := func(host Host) connection {
		return connection{host.Label, strings.ToLower(host.Hostname), host.Username, host.JumpHostID, host.Port}
	}
	hosts := append([]Host(nil), existing...)
	byConnection := make(map[connection]string, len(existing))
	byID := make(map[string]bool, len(existing))
	for _, host := range hosts {
		host = NormalizeHost(host)
		if host.ID != "" && host.Protocol == ProtocolSSH {
			k := key(host)
			if byConnection[k] == "" {
				byConnection[k] = host.ID
			}
		}
		byID[host.ID] = true
	}
	for _, entry := range entries {
		if entry.Issue != "" {
			continue
		}
		parent := ""
		for _, hop := range entry.Route {
			host := NormalizeHost(hop.Host)
			host.JumpHostID = parent
			k := key(host)
			if id := byConnection[k]; id != "" {
				parent = id
				continue
			}
			encoded, _ := json.Marshal(k)
			digest := sha256.Sum256(encoded)
			base := fmt.Sprintf("ssh-config-%x", digest[:12])
			host.ID = base
			for suffix := 2; byID[host.ID]; suffix++ {
				host.ID = fmt.Sprintf("%s-%d", base, suffix)
			}
			hosts = append(hosts, host)
			byConnection[k], byID[host.ID] = host.ID, true
			parent = host.ID
		}
	}
	return hosts, len(hosts) - len(existing)
}
