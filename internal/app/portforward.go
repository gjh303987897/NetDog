package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

type portRuntime struct {
	cancel   context.CancelFunc
	listener net.Listener
	client   *ssh.Client
	latency  sshTransport.LatencySample // guarded by App.portMu
	traffic  *portTraffic
}

type portTraffic struct {
	sent, received atomic.Int64
}

func (r *portRuntime) close() {
	r.cancel()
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
	run := a.portRuns[id]
	return run != nil && run.listener != nil
}

// PortStatus returns the latest forward state message.
func (a *App) PortStatus(id string) string {
	a.portMu.Lock()
	defer a.portMu.Unlock()
	return a.portStatusLocked(id)
}

func (a *App) portStatusLocked(id string) string {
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

type portStats struct {
	running, connecting, failed, hasTraffic bool
	status                                  string
	sent, received                          int64
	latency                                 sshTransport.LatencySample
}

func (a *App) portStats(id string) portStats {
	a.portMu.Lock()
	defer a.portMu.Unlock()
	stats := portStats{status: a.portStatusLocked(id), failed: a.portErrors[id] != ""}
	if run := a.portRuns[id]; run != nil {
		stats.running = run.listener != nil
		stats.connecting = !stats.running
		stats.latency = run.latency
	}
	if traffic := a.portTraffic[id]; traffic != nil {
		stats.hasTraffic = true
		stats.sent = traffic.sent.Load()
		stats.received = traffic.received.Load()
	}
	return stats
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
			host = candidate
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

	runCtx, cancel := context.WithCancel(context.Background())
	run := &portRuntime{cancel: cancel, traffic: &portTraffic{}}
	a.portMu.Lock()
	if a.portRuns[id] != nil {
		a.portMu.Unlock()
		cancel()
		return
	}
	a.portRuns[id] = run
	a.portStatus[id] = i18n.M("Connecting...")
	delete(a.portErrors, id)
	a.portMu.Unlock()
	a.refresh()

	go func() {
		ctx, cancel := context.WithTimeout(runCtx, 20*time.Second)
		a.stateMu.Lock()
		knownHosts := a.knownHostsPath
		verify := a.Settings.VerifyHostKeys
		a.stateMu.Unlock()
		client, err := sshTransport.DialClientRouteWithApproval(ctx, route, knownHosts, verify, a.approveHostKey)
		cancel()
		if err != nil {
			a.finishPortForward(id, run, err)
			return
		}
		listener, err := (&net.ListenConfig{}).Listen(runCtx, "tcp", forward.ListenAddress())
		if err != nil {
			_ = client.Close()
			a.finishPortForward(id, run, err)
			return
		}
		a.portMu.Lock()
		if a.portRuns[id] != run {
			a.portMu.Unlock()
			_ = listener.Close()
			_ = client.Close()
			return
		}
		run.listener, run.client = listener, client
		a.portTraffic[id] = run.traffic
		a.portStatus[id] = i18n.M("Running")
		a.portMu.Unlock()
		a.refresh()

		go sshTransport.MonitorClientLatency(runCtx, client, 5*time.Second, 2*time.Second, func(sample sshTransport.LatencySample) {
			a.portMu.Lock()
			run.latency = sample
			a.portMu.Unlock()
		})
		go func() {
			_ = client.Wait()
			a.finishPortForward(id, run, nil)
		}()

		destination := forward.DestinationAddress()
		for {
			conn, err := listener.Accept()
			if err != nil {
				a.finishPortForward(id, run, nil)
				return
			}
			go run.tunnel(runCtx, conn, destination)
		}
	}()
}

func (a *App) finishPortForward(id string, run *portRuntime, err error) {
	a.portMu.Lock()
	if a.portRuns[id] != run {
		a.portMu.Unlock()
		return
	}
	delete(a.portRuns, id)
	if err != nil {
		a.portErrors[id] = err.Error()
		delete(a.portStatus, id)
	} else {
		a.portStatus[id] = i18n.M("Disconnected")
	}
	a.portMu.Unlock()
	run.close()
	a.refresh()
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

func (r *portRuntime) tunnel(ctx context.Context, local net.Conn, destination string) {
	defer local.Close()
	stop := context.AfterFunc(ctx, func() { _ = local.Close() })
	defer stop()
	remote, err := r.client.DialContext(ctx, "tcp", destination)
	if err != nil {
		return
	}
	defer remote.Close()
	// Forward EOF to the peer while allowing it to finish sending a reply.
	var copyUpstream sync.WaitGroup
	copyUpstream.Go(func() {
		copyPortTraffic(remote, local, &r.traffic.sent)
	})
	copyPortTraffic(local, remote, &r.traffic.received)
	copyUpstream.Wait()
}

func copyPortTraffic(dst net.Conn, src net.Conn, bytes *atomic.Int64) {
	_, err := io.Copy(portTrafficWriter{dst, bytes}, src)
	if half, ok := dst.(interface{ CloseWrite() error }); ok && err == nil && half.CloseWrite() == nil {
		return
	}
	_ = dst.Close()
	_ = src.Close()
}

type portTrafficWriter struct {
	io.Writer
	bytes *atomic.Int64
}

func (w portTrafficWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.bytes.Add(int64(n))
	return n, err
}
