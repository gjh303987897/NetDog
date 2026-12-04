package app

import (
	"context"
	"slices"
	"time"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/monitor"
	sshTransport "netdog/internal/transport/ssh"
)

type hostOSProbe struct {
	route  []domain.Host
	cancel context.CancelFunc
}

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
	a.startHostOSProbe(conn, route, false)
}

func (a *App) redetectHostOS(host domain.Host) {
	route, err := a.sshRoute(host)
	if err != nil {
		a.setNotice(notificationError, i18n.M("Could not identify the host system: %s", a.T(err.Error())))
		return
	}
	var current *sshTransport.Conn
	for _, conn := range a.sessionConns {
		if slices.EqualFunc(conn.Route(), route, sameHostOSEndpoint) {
			current = conn
			break
		}
	}
	a.startHostOSProbe(current, route, true)
}

func (a *App) startHostOSProbe(conn *sshTransport.Conn, route []domain.Host, manual bool) {
	if len(route) == 0 {
		return
	}
	id := route[len(route)-1].ID
	if id == "" || a.hostWaitingForOS(id, route, manual) < 0 {
		return
	}
	if pending := a.hostOSProbes[id]; pending != nil {
		if !manual && slices.EqualFunc(pending.route, route, sameHostOSEndpoint) {
			return
		}
		pending.cancel()
	}
	timeout := 5 * time.Second
	if manual {
		timeout = 20 * time.Second
		a.setNotice(notificationInfo, i18n.M("Identifying the host system…"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	probe := &hostOSProbe{route: route, cancel: cancel}
	a.hostOSProbes[id] = probe
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	go func() {
		defer cancel()
		var dialError error
		var exec monitor.Executor
		if conn != nil {
			exec = func(ctx context.Context, command string) ([]byte, error) {
				return conn.ExecLimited(ctx, command, 8<<10)
			}
		} else {
			client, err := sshTransport.DialClientRouteWithApproval(ctx, route, known, verify, a.approveHostKey)
			dialError = err
			if client != nil {
				defer client.Close()
				exec = func(ctx context.Context, command string) ([]byte, error) {
					return sshTransport.ExecClientLimited(ctx, client, command, 8<<10)
				}
			}
		}
		var os domain.HostOS
		if exec != nil {
			os = monitor.DetectHostOS(ctx, exec)
		}
		a.update(func() {
			if a.hostOSProbes[id] != probe {
				return
			}
			delete(a.hostOSProbes, id)
			if os == "" || ctx.Err() != nil {
				if manual {
					if dialError != nil {
						a.setNotice(notificationError, i18n.M("Could not identify the host system: %s", dialError))
					} else {
						a.setNotice(notificationError, i18n.M("Could not identify the host system."))
					}
				}
				return
			}
			if i := a.hostWaitingForOS(id, route, manual); i >= 0 {
				a.Hosts[i].DetectedOS = os
				if a.hostEditor && a.editingHost == id && sameHostOSEndpoint(domain.NormalizeHost(a.hostDraft), a.Hosts[i]) {
					a.hostDraft.DetectedOS = os
				}
				_ = a.persist()
			}
			if manual {
				a.setNotice(notificationInfo, i18n.Message{})
			}
		})
	}()
}

func (a *App) hostWaitingForOS(id string, connectedRoute []domain.Host, manual bool) int {
	for i, host := range a.Hosts {
		if host.ID != id {
			continue
		}
		if !manual && (domain.ParseHostOS(string(host.OSOverride)) != "" || domain.ParseHostOS(string(host.DetectedOS)) != "") {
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
