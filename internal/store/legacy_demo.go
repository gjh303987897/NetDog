package store

import (
	"fmt"
	"os"
	"slices"

	"netdog/internal/domain"
)

// removeLegacyDemo removes only exact, unmodified seeds from pre-v4 vaults.
// References from user-created forwards protect their host, and references from
// remaining hosts protect their keys.
func removeLegacyDemo(state *State) bool {
	originalHosts := make(map[string]domain.Host, len(state.Hosts))
	for _, host := range state.Hosts {
		originalHosts[host.ID] = host
	}
	protectedHosts := make(map[string]bool)
	changed := false
	state.Ports = slices.DeleteFunc(state.Ports, func(port domain.PortForward) bool {
		host, exists := originalHosts[port.HostID]
		if domain.IsLegacyDemoForward(port) && (!exists || domain.IsLegacyDemoHost(host)) {
			changed = true
			return true
		}
		protectedHosts[port.HostID] = true
		return false
	})
	removedHosts := make(map[string]domain.Protocol)
	state.Hosts = slices.DeleteFunc(state.Hosts, func(host domain.Host) bool {
		if domain.IsLegacyDemoHost(host) && !protectedHosts[host.ID] {
			removedHosts[host.ID] = host.Protocol
			changed = true
			return true
		}
		return false
	})
	if _, removed := removedHosts[state.Selected]; removed {
		state.Selected = ""
	}
	referencedKeys := make(map[string]bool)
	for _, host := range state.Hosts {
		referencedKeys[host.IdentityFileID] = true
	}
	state.Keys = slices.DeleteFunc(state.Keys, func(key domain.SSHKey) bool {
		remove := domain.IsLegacyDemoKey(key) && !referencedKeys[key.ID]
		changed = changed || remove
		return remove
	})
	state.Snippets = slices.DeleteFunc(state.Snippets, func(snippet domain.Snippet) bool {
		remove := domain.IsLegacyDemoSnippet(snippet)
		changed = changed || remove
		return remove
	})
	state.Known = slices.DeleteFunc(state.Known, func(host domain.KnownHost) bool {
		remove := domain.IsLegacyDemoKnownHost(host)
		changed = changed || remove
		return remove
	})
	removedSessions := make(map[string]bool)
	state.OpenTabs = slices.DeleteFunc(state.OpenTabs, func(session domain.Session) bool {
		protocol, removed := removedHosts[session.HostID]
		if removed && protocol != domain.ProtocolLocal {
			removedSessions[session.ID] = true
			return true
		}
		return false
	})
	for i := range state.OpenTabs {
		// Local terminals do not need a saved host record. Retain their tabs,
		// including older tabs saved without the explicit Local flag.
		if removedHosts[state.OpenTabs[i].HostID] == domain.ProtocolLocal {
			state.OpenTabs[i].Local = true
		}
	}
	if len(removedSessions) > 0 {
		pruneDemoLayouts(state, removedSessions)
	}
	return changed
}

func pruneDemoLayouts(state *State, removed map[string]bool) {
	nextLayouts := make(map[string]*domain.Pane)
	for rootID, layout := range state.Layouts {
		for sessionID := range removed {
			layout, _ = domain.RemovePane(layout, sessionID)
		}
		nextRootID := rootID
		if removed[rootID] {
			nextRootID = ""
			if leaves := domain.PaneSessions(layout); len(leaves) > 0 {
				nextRootID = leaves[0]
			}
		}
		if layout != nil && !layout.Leaf() {
			nextLayouts[nextRootID] = layout
		}
		for i := range state.OpenTabs {
			tab := &state.OpenTabs[i]
			if tab.ID == rootID || tab.RootID == rootID {
				if layout == nil || layout.Leaf() || tab.ID == nextRootID {
					tab.RootID = ""
				} else {
					tab.RootID = nextRootID
				}
			}
		}
	}
	// Also detach surviving tabs from a removed root if the original layout
	// was missing or invalid.
	for i := range state.OpenTabs {
		tab := &state.OpenTabs[i]
		if removed[tab.RootID] && nextLayouts[tab.RootID] == nil {
			tab.RootID = ""
		}
	}
	state.Layouts = nextLayouts
}

const demoBackupSuffix = ".before-demo-cleanup"

func (s *Store) backupBeforeDemoCleanup(data []byte) error {
	path := s.path + demoBackupSuffix
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("demo cleanup backup is not a regular file")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}
