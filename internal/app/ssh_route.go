package app

import (
	"netdog/internal/domain"

	"github.com/egoist/mygo/ui"
)

func hasSSHService(host domain.Host) bool {
	switch domain.NormalizeHost(host).Protocol {
	case domain.ProtocolSSH, domain.ProtocolMosh, domain.ProtocolET:
		return true
	default:
		return false
	}
}

// sshRoute snapshots endpoints and attaches a signer resolver to each hop.
func (a *App) sshRoute(host domain.Host) ([]domain.Host, error) { return a.sshRouteFor(host, false) }

func (a *App) sshRouteFor(host domain.Host, draft bool) ([]domain.Host, error) {
	// SFTP and forwarding for Mosh/ET hosts still use their SSH endpoint.
	// Jump configuration itself is available only for SSH hosts.
	if host.JumpHostID == "" && (host.Protocol == domain.ProtocolMosh || host.Protocol == domain.ProtocolET) {
		host.Protocol = domain.ProtocolSSH
	}
	route, err := domain.SSHRoute(host, a.Hosts)
	if err != nil {
		return nil, err
	}
	for i := range route {
		route[i] = a.authorizeSSHHost(route[i], draft && i == len(route)-1)
	}
	return route, nil
}

func (a *App) validateHostRoute(host domain.Host) error {
	// Editing a jump host must not break the protocol/route of its dependents.
	hosts := append([]domain.Host(nil), a.Hosts...)
	for i := range hosts {
		if hosts[i].ID == host.ID {
			hosts[i] = host
		}
	}
	if err := connectionRouteError(host, hosts); err != nil {
		return err
	}
	for _, dependent := range hosts {
		if dependent.JumpHostID == host.ID && host.ID != "" {
			if err := connectionRouteError(dependent, hosts); err != nil {
				return err
			}
		}
	}
	return nil
}

func connectionRouteError(host domain.Host, hosts []domain.Host) error {
	if host.Protocol == domain.ProtocolVNC && host.JumpHostID != "" {
		_, err := domain.SSHJumpRoute(host.JumpHostID, hosts)
		return err
	}
	if host.Protocol == domain.ProtocolSSH || host.JumpHostID != "" {
		_, err := domain.SSHRoute(host, hosts)
		return err
	}
	return nil
}

func (a *App) jumpHostSelector(c *ui.Context) {
	ui.Text(c, a.T("Jump host")).FontSize(12).TextColor(c.Theme().TextMuted)
	values := []string{""}
	labels := []string{a.T("Direct connection")}
	selected := labels[0]
	found := a.hostDraft.JumpHostID == ""
	counts := make(map[string]int)
	for _, host := range a.Hosts {
		if host.ID != a.hostDraft.ID && domain.NormalizeHost(host).Protocol == domain.ProtocolSSH {
			counts[host.Label+" · "+host.Address()]++
		}
	}
	for _, host := range a.Hosts {
		if host.ID == a.hostDraft.ID || domain.NormalizeHost(host).Protocol != domain.ProtocolSSH {
			continue
		}
		values = append(values, host.ID)
		label := host.Label + " · " + host.Address()
		// Disambiguate duplicate names/addresses without translating user data.
		if counts[label] > 1 {
			label += " [" + host.ID + "]"
		}
		labels = append(labels, label)
		if host.ID == a.hostDraft.JumpHostID {
			selected, found = label, true
		}
	}
	if !found {
		values = append(values, a.hostDraft.JumpHostID)
		selected = a.T("Unavailable jump host") + " [" + a.hostDraft.JumpHostID + "]"
		labels = append(labels, selected)
	}
	if ui.Select(c, &selected, labels).Label(a.T("Jump host")).Changed() {
		for i, label := range labels {
			if selected == label {
				a.hostDraft.JumpHostID = values[i]
				break
			}
		}
	}
	ui.Text(c, a.T("Connect through a saved SSH host. Its own jump host is followed automatically.")).
		FontSize(11).TextColor(c.Theme().TextMuted)
}
