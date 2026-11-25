package app

import (
	"context"
	"errors"
	"image"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/transport/proxmox"
	"netdog/internal/transport/rdp"
	"netdog/internal/transport/remotedesktop"
	sshTransport "netdog/internal/transport/ssh"
	"netdog/internal/transport/vnc"
)

type openRemoteDesktop func(context.Context) (remotedesktop.Client, error)

type desktopRun struct {
	cancel    context.CancelFunc
	frames    atomic.Pointer[image.RGBA]
	input     chan remotedesktop.Input
	accepting atomic.Bool
}

type remoteDesktop struct {
	open           openRemoteDesktop
	run            *desktopRun
	bitmap         *ui.Bitmap
	controls       desktopControls
	fullscreen     bool
	windowedBefore bool
}

func (a *App) snapshotJump(id string) (desktopDial, error) {
	if id == "" {
		return nil, nil
	}
	route, err := domain.SSHJumpRoute(id, a.Hosts)
	if err != nil {
		return nil, err
	}
	for i := range route {
		route[i] = a.resolveHostCredentials(route[i])
	}
	return a.desktopDial(route), nil
}

type desktopDial func(context.Context) (*ssh.Client, error)

func (a *App) desktopDial(route []domain.Host) desktopDial {
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	return func(ctx context.Context) (*ssh.Client, error) {
		return sshTransport.DialClientRouteWithApproval(ctx, route, known, verify, a.approveHostKey)
	}
}

type desktopStream struct {
	io.ReadWriteCloser
	closeRoute func()
	closeOnce  sync.Once
}

func (s *desktopStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.closeRoute()
		err = s.ReadWriteCloser.Close()
	})
	return err
}

func openVNC(ctx context.Context, host domain.Host, route desktopDial) (remotedesktop.Client, error) {
	var stream io.ReadWriteCloser
	if route == nil {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", host.Address())
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, remotedesktop.ErrConnection
		}
		stream = conn
	} else {
		jump, err := route(ctx)
		if err != nil {
			return nil, err
		}
		conn, err := jump.DialContext(ctx, "tcp", host.Address())
		if err != nil {
			_ = jump.Close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, remotedesktop.ErrConnection
		}
		stream = &desktopStream{ReadWriteCloser: conn, closeRoute: func() { _ = jump.Close() }}
	}
	return vnc.Open(ctx, stream, host.Password)
}

func (a *App) startDesktopHost(id string, host domain.Host) {
	open := func(ctx context.Context) (remotedesktop.Client, error) {
		return nil, remotedesktop.ErrConnection
	}
	if err := host.ValidateRemoteDesktop(); err != nil {
		open = func(context.Context) (remotedesktop.Client, error) { return nil, err }
	} else if host.Protocol == domain.ProtocolVNC {
		route, err := a.snapshotJump(host.JumpHostID)
		open = func(ctx context.Context) (remotedesktop.Client, error) {
			if err != nil {
				return nil, err
			}
			return openVNC(ctx, host, route)
		}
	} else {
		open = func(ctx context.Context) (remotedesktop.Client, error) {
			if host.JumpHostID != "" {
				return nil, domain.ErrJumpHostProtocol
			}
			user, realm := host.RDPLogin()
			return rdp.Open(ctx, host.Address(), user, realm, host.Password, host.RDPCertificate)
		}
	}
	a.addRemoteDesktop(id, open)
}

func (a *App) testDesktopHost(ctx context.Context, host domain.Host, known string, verify bool, hops []domain.Host) (i18n.Message, error) {
	if host.Protocol == domain.ProtocolRDP {
		user, realm := host.RDPLogin()
		if err := rdp.Test(ctx, host.Address(), user, realm, host.Password, host.RDPCertificate); err != nil {
			return i18n.Message{}, desktopProblem(err)
		}
		return i18n.M("RDP authentication succeeded."), nil
	} else {
		var route desktopDial
		if len(hops) > 0 {
			route = func(ctx context.Context) (*ssh.Client, error) {
				return sshTransport.DialClientRouteWithApproval(ctx, hops, known, verify, a.approveHostKey)
			}
		}
		client, err := openVNC(ctx, host, route)
		if err != nil {
			return i18n.Message{}, desktopProblem(err)
		}
		_ = client.Close()
	}
	return i18n.M("Connected"), nil
}

func (a *App) openPVEConsole(config domain.ProxmoxConnection, guest proxmox.Resource) {
	route, err := a.snapshotJump(config.JumpHostID)
	if err != nil {
		a.proxmox.notice = i18n.M(err.Error())
		if session := a.proxmox.session; session != nil {
			session.notice = a.proxmox.notice
		}
		return
	}
	// The tab owns its own API connection and SSH route. Closing or switching
	// the inventory panel does not disconnect remote desktops.
	open := func(ctx context.Context) (remotedesktop.Client, error) {
		var jump *ssh.Client
		var dial func(context.Context, string, string) (net.Conn, error)
		if route != nil {
			var err error
			jump, err = route(ctx)
			if err != nil {
				return nil, err
			}
			dial = jump.DialContext
		}
		client, err := proxmox.New(config, dial)
		if err != nil {
			if jump != nil {
				_ = jump.Close()
			}
			return nil, err
		}
		cleanup := func() {
			client.Close()
			if jump != nil {
				_ = jump.Close()
			}
		}
		stream, password, err := client.OpenConsole(ctx, guest)
		if err != nil {
			cleanup()
			return nil, err
		}
		return vnc.Open(ctx, &desktopStream{ReadWriteCloser: stream, closeRoute: cleanup}, password)
	}
	a.CloseSFTP()
	id := a.newSessionID()
	a.Sessions = append(a.Sessions, domain.NormalizeSession(domain.Session{
		ID: id, Title: guest.Label(), Desktop: domain.DesktopProxmox,
	}))
	a.focusNewPane(id)
	a.Section = SectionHosts
	if a.mobile != nil {
		a.mobile.page = mobileSessions
		a.monitorOpen = false
	}
	a.addRemoteDesktop(id, open)
}

func (a *App) addRemoteDesktop(id string, open openRemoteDesktop) {
	desktop := &remoteDesktop{open: open, controls: desktopControls{zoom: 1}}
	a.remoteDesktops[id] = desktop
	a.connectRemoteDesktop(id, desktop)
}

func (a *App) connectRemoteDesktop(id string, desktop *remoteDesktop) {
	if desktop.run != nil {
		desktop.run.cancel()
	}
	desktop.releaseBitmap()
	desktop.controls.resetInput()
	ctx, cancel := context.WithCancel(context.Background())
	run := &desktopRun{cancel: cancel, input: make(chan remotedesktop.Input, 256)}
	desktop.run = run
	a.setSessionStatus(id, domain.SessionConnecting)
	go a.runRemoteDesktop(ctx, id, desktop, run)
}

func (a *App) runRemoteDesktop(ctx context.Context, id string, desktop *remoteDesktop, run *desktopRun) {
	setStatus := func(status domain.SessionStatus, err error) {
		a.update(func() {
			if a.remoteDesktops[id] != desktop || desktop.run != run || ctx.Err() != nil {
				return
			}
			desktop.controls.resetInput()
			if status == domain.SessionReconnecting || status == domain.SessionClosed {
				desktop.releaseBitmap()
			}
			if err != nil {
				a.setSessionError(id, desktopProblem(err).Error())
			} else {
				a.setSessionStatus(id, status)
				if status == domain.SessionConnected && a.Active == id {
					a.pendingTerminalFocus = id
				}
			}
		})
	}
	const maxRetries = 2
	var err error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			setStatus(domain.SessionReconnecting, nil)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		connect, cancel := context.WithTimeout(ctx, 30*time.Second)
		var client remotedesktop.Client
		client, err = desktop.open(connect)
		cancel()
		if err != nil {
			if attempt > 0 && errors.Is(desktopProblem(err), remotedesktop.ErrConnection) {
				continue
			}
			break
		}
		if ctx.Err() != nil {
			_ = client.Close()
			return
		}
		// Inputs from the previous transport must never replay after a reconnect.
		for len(run.input) > 0 {
			<-run.input
		}
		run.accepting.Store(true)
		setStatus(domain.SessionConnected, nil)
		started := time.Now()
		err = a.readRemoteDesktop(ctx, client, run)
		run.accepting.Store(false)
		run.frames.Store(nil)
		if ctx.Err() != nil {
			return
		}
		if !errors.Is(desktopProblem(err), remotedesktop.ErrConnection) {
			break
		}
		if time.Since(started) > time.Minute {
			attempt = 0
		}
	}
	setStatus(domain.SessionClosed, err)
}

func (a *App) readRemoteDesktop(ctx context.Context, client remotedesktop.Client, run *desktopRun) error {
	connection, cancel := context.WithCancel(ctx)
	defer cancel()
	inputErr := make(chan error, 1)
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		for {
			select {
			case <-connection.Done():
				return
			case in := <-run.input:
				timeout := 5 * time.Second
				if in.Kind == remotedesktop.Text {
					timeout = 15 * time.Second
				}
				call, stop := context.WithTimeout(connection, timeout)
				err := client.Send(call, in)
				stop()
				if err != nil {
					inputErr <- err
					cancel()
					return
				}
			}
		}
	}()
	err := client.Run(connection, func(frame *image.RGBA) {
		run.frames.Store(frame)
		a.refresh()
	})
	cancel()
	_ = client.Close()
	<-inputDone
	select {
	case err := <-inputErr:
		return err
	default:
		return err
	}
}

func desktopProblem(err error) error {
	var networkError net.Error
	switch {
	case err == nil, errors.Is(err, net.ErrClosed), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError):
		return remotedesktop.ErrConnection
	default:
		return err
	}
}

func (a *App) closeRemoteDesktop(id string) {
	if desktop := a.remoteDesktops[id]; desktop != nil {
		delete(a.remoteDesktops, id)
		desktop.run.cancel()
		desktop.releaseBitmap()
		a.exitDesktopFullScreen(desktop)
	}
}

func (d *remoteDesktop) releaseBitmap() {
	if d.bitmap != nil {
		d.bitmap.ReleasePixels()
		d.bitmap = nil
	}
}

func (a *App) toggleDesktopFullScreen(id string, d *remoteDesktop) {
	if d.fullscreen {
		a.exitDesktopFullScreen(d)
	} else {
		d.fullscreen = true
		d.windowedBefore = a.mobile == nil && a.Window != nil && !a.Window.IsFullScreen()
		if d.windowedBefore {
			a.Window.SetFullScreen(true)
		}
	}
	a.pendingTerminalFocus = id
}

func (a *App) exitDesktopFullScreen(d *remoteDesktop) {
	if !d.fullscreen {
		return
	}
	if d.windowedBefore && a.Window != nil {
		a.Window.SetFullScreen(false)
	}
	d.fullscreen, d.windowedBefore = false, false
}

func (d *remoteDesktop) send(input remotedesktop.Input) {
	if d.run == nil || !d.run.accepting.Load() {
		return
	}
	// Reserve room for key/pointer releases when a slow connection has a
	// backlog of hover or scroll events. Input never blocks the window.
	if (input.Kind == remotedesktop.Move || input.Kind == remotedesktop.Scroll) &&
		len(d.run.input) >= cap(d.run.input)/2 {
		return
	}
	select {
	case d.run.input <- input:
	default:
	}
}
