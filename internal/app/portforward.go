package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

type portRuntime struct {
	listener net.Listener
	client   *ssh.Client
}

func (r *portRuntime) close() {
	if r.listener != nil {
		_ = r.listener.Close()
	}
	if r.client != nil {
		_ = r.client.Close()
	}
}

// PortRunning reports whether a saved forward has a live listener.
func (a *App) PortRunning(id string) bool {
	a.portMu.Lock()
	defer a.portMu.Unlock()
	return a.portRuns[id] != nil
}

// PortStatus returns the latest forward state message.
func (a *App) PortStatus(id string) string {
	a.portMu.Lock()
	defer a.portMu.Unlock()
	if message := a.portErrors[id]; message != "" {
		return a.T(message)
	}
	return a.portStatus[id].Text(a.Locale())
}

// PortFailed reports whether the forward's last start attempt failed.
func (a *App) PortFailed(id string) bool {
	a.portMu.Lock()
	defer a.portMu.Unlock()
	return a.portErrors[id] != ""
}

func (a *App) portForwardHostLabel(id string) string {
	for _, host := range a.Hosts {
		if id == "" || host.ID != id || !hasSSHService(host) {
			continue
		}
		host = domain.NormalizeHost(host)
		if host.Hostname == "" {
			break
		}
		return a.T("SSH host: %s", host.Label+" · "+host.Address())
	}
	return a.T("Saved SSH host unavailable")
}

// StartPortForward opens a local listener tunneled through SSH.
func (a *App) StartPortForward(id string) {
	a.portMu.Lock()
	if a.portRuns[id] != nil {
		a.portMu.Unlock()
		return
	}
	a.portMu.Unlock()

	var forward domain.PortForward
	found := false
	for _, candidate := range a.Ports {
		if candidate.ID == id {
			forward = candidate
			found = true
			break
		}
	}
	if !found {
		return
	}
	if err := validateForward(forward); err != nil {
		a.setPortError(id, err)
		return
	}
	var host domain.Host
	for _, candidate := range a.Hosts {
		if candidate.ID == forward.HostID {
			host = a.resolveHostCredentials(candidate)
			break
		}
	}
	if host.Hostname == "" || !hasSSHService(host) {
		a.setPortError(id, fmt.Errorf("forward needs a saved SSH host"))
		return
	}
	route, err := a.sshRoute(host)
	if err != nil {
		a.setPortError(id, err)
		return
	}

	a.portMu.Lock()
	a.portStatus[id] = i18n.M("Connecting...")
	delete(a.portErrors, id)
	a.portMu.Unlock()
	a.refresh()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		a.stateMu.Lock()
		knownHosts := a.knownHostsPath
		verify := a.Settings.VerifyHostKeys
		a.stateMu.Unlock()
		client, err := sshTransport.DialClientRouteWithApproval(ctx, route, knownHosts, verify, a.approveHostKey)
		if err != nil {
			a.setPortError(id, err)
			return
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(forward.LocalPort)))
		if err != nil {
			_ = client.Close()
			a.setPortError(id, err)
			return
		}
		runtime := &portRuntime{listener: listener, client: client}
		a.portMu.Lock()
		a.portRuns[id] = runtime
		a.portStatus[id] = i18n.M("Listening on 127.0.0.1:%d", forward.LocalPort)
		a.portMu.Unlock()
		a.refresh()

		go func() {
			_ = client.Wait()
			a.portMu.Lock()
			stillCurrent := a.portRuns[id] == runtime
			if stillCurrent {
				delete(a.portRuns, id)
				a.portStatus[id] = i18n.M("Disconnected")
			}
			a.portMu.Unlock()
			_ = listener.Close()
			if stillCurrent {
				a.refresh()
			}
		}()

		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go tunnel(conn, client, forward)
		}
	}()
}

// StopPortForward closes a listener and its SSH client.
func (a *App) StopPortForward(id string) {
	a.portMu.Lock()
	runtime := a.portRuns[id]
	delete(a.portRuns, id)
	delete(a.portErrors, id)
	if runtime != nil {
		a.portStatus[id] = i18n.M("Stopped")
	}
	a.portMu.Unlock()
	if runtime != nil {
		runtime.close()
		a.refresh()
	}
}

// StopAllPortForwards closes every listener at shutdown.
func (a *App) StopAllPortForwards() {
	a.portMu.Lock()
	runtimes := make([]*portRuntime, 0, len(a.portRuns))
	for id, runtime := range a.portRuns {
		runtimes = append(runtimes, runtime)
		delete(a.portRuns, id)
	}
	a.portMu.Unlock()
	for _, runtime := range runtimes {
		runtime.close()
	}
}

func (a *App) setPortError(id string, err error) {
	a.portMu.Lock()
	a.portErrors[id] = err.Error()
	delete(a.portStatus, id)
	a.portMu.Unlock()
	a.refresh()
}

func (a *App) refresh() {
	if a.Window != nil {
		a.Window.Invalidate()
	}
}

func validateForward(forward domain.PortForward) error {
	if forward.LocalPort < 1 || forward.LocalPort > 65535 {
		return fmt.Errorf("local port must be between 1 and 65535")
	}
	if forward.RemotePort < 1 || forward.RemotePort > 65535 {
		return fmt.Errorf("remote port must be between 1 and 65535")
	}
	if forward.RemoteHost == "" {
		return fmt.Errorf("remote host is required")
	}
	return nil
}

func tunnel(local net.Conn, client *ssh.Client, forward domain.PortForward) {
	defer local.Close()
	remote, err := client.Dial("tcp", net.JoinHostPort(forward.RemoteHost, fmt.Sprint(forward.RemotePort)))
	if err != nil {
		return
	}
	defer remote.Close()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(remote, local)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(local, remote)
		done <- struct{}{}
	}()
	<-done
}
