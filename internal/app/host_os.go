package app

import (
	"context"
	"slices"
	"time"

	"netdog/internal/domain"
	"netdog/internal/monitor"
	sshTransport "netdog/internal/transport/ssh"
)

func sameHostOSEndpoint(first, second domain.Host) bool {
	return first.Protocol == second.Protocol && first.Hostname == second.Hostname &&
		first.Port == second.Port && first.Username == second.Username && first.JumpHostID == second.JumpHostID
}

// The same private address can refer to another machine after changing a jump.
func invalidateHostOSRoutes(editedID string, hosts []domain.Host) {
	for i, host := range hosts {
		if host.DetectedOS == "" {
			continue
		}
		route, _ := domain.SSHRoute(host, hosts)
		if host.ID == editedID || slices.ContainsFunc(route, func(hop domain.Host) bool { return hop.ID == editedID }) {
			hosts[i].DetectedOS = ""
		}
	}
}

func (a *App) probeSavedHostOS(conn *sshTransport.Conn, route []domain.Host) {
	if len(route) == 0 {
		return
	}
	id := route[len(route)-1].ID
	if id == "" || a.hostWaitingForOS(id, route) < 0 {
		return
	}
	if pending := a.hostOSProbes[id]; pending != nil && slices.EqualFunc(pending.Route(), route, sameHostOSEndpoint) {
		return
	}
	a.hostOSProbes[id] = conn
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		os := monitor.DetectHostOS(ctx, func(ctx context.Context, command string) ([]byte, error) {
			return conn.ExecLimited(ctx, command, 8<<10)
		})
		a.update(func() {
			if a.hostOSProbes[id] != conn {
				return
			}
			delete(a.hostOSProbes, id)
			if os == "" {
				return
			}
			if i := a.hostWaitingForOS(id, route); i >= 0 {
				a.Hosts[i].DetectedOS = os
				if a.hostEditor && a.editingHost == id && sameHostOSEndpoint(domain.NormalizeHost(a.hostDraft), a.Hosts[i]) {
					a.hostDraft.DetectedOS = os
				}
				_ = a.persist()
			}
		})
	}()
}

func (a *App) hostWaitingForOS(id string, connectedRoute []domain.Host) int {
	for i, host := range a.Hosts {
		if host.ID != id {
			continue
		}
		if domain.ParseHostOS(string(host.OSOverride)) != "" || domain.ParseHostOS(string(host.DetectedOS)) != "" {
			break
		}
		route, err := domain.SSHRoute(host, a.Hosts)
		if err == nil && slices.EqualFunc(route, connectedRoute, sameHostOSEndpoint) {
			return i
		}
		break
	}
	return -1
}
