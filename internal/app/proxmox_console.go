package app

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/transport/proxmox"
)

type proxmoxConsole struct {
	config  domain.ProxmoxConnection
	guest   proxmox.Resource
	request *proxmoxRequest
	stream  *proxmoxConsoleStream
}

type proxmoxConsoleStream struct {
	*proxmox.Terminal
	release   func()
	closeOnce sync.Once
}

func (s *proxmoxConsoleStream) Close() error {
	var err error
	s.closeOnce.Do(func() {
		err = s.Terminal.Close()
		s.release()
	})
	return err
}

func (a *App) openProxmoxTerminal(config domain.ProxmoxConnection, guest proxmox.Resource) {
	id := a.newSessionID()
	console := &proxmoxConsole{config: config, guest: guest}
	if a.proxmox.consoles == nil {
		a.proxmox.consoles = make(map[string]*proxmoxConsole)
	}
	a.proxmox.consoles[id] = console
	a.addSessionTab(domain.Session{ID: id, Title: guest.Label(), Kind: domain.SessionProxmoxConsole})
	a.trackRecentConnection(id, proxmoxConnectionRef(config.ID))
	a.connectProxmoxTerminal(id, console)
}

func (a *App) connectProxmoxTerminal(id string, console *proxmoxConsole) {
	a.releaseProxmoxTerminal(id, console)
	route, err := a.snapshotJump(console.config.JumpHostID)
	if err != nil {
		a.setSessionError(id, err.Error())
		return
	}
	config, guest := console.config, console.guest
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	request := &proxmoxRequest{cancel: cancel}
	console.request = request
	a.setSessionStatus(id, domain.SessionConnecting)
	go func() {
		defer cancel()
		stream, err := dialProxmoxTerminal(ctx, config, guest, route)
		a.update(func() {
			if a.proxmox.consoles[id] != console || console.request != request || ctx.Err() != nil {
				if stream != nil {
					go stream.Close()
				}
				if console.request != request || a.proxmox.consoles[id] != console {
					return
				}
				err = ctx.Err()
			}
			console.request = nil
			if err != nil {
				a.setSessionError(id, proxmoxNotice(err).Text("en"))
				return
			}
			console.stream = stream
			a.attachProxmoxTerminal(id, console, stream)
		})
	}()
}

func dialProxmoxTerminal(ctx context.Context, config domain.ProxmoxConnection, guest proxmox.Resource, route desktopDial) (*proxmoxConsoleStream, error) {
	client, tunnel, err := dialProxmox(ctx, config, route)
	if err != nil {
		return nil, err
	}
	release := func() { closeProxmoxResources(client, tunnel) }
	current, err := client.ResolveGuest(ctx, guest)
	if err != nil {
		release()
		return nil, err
	}
	if current.Status != "running" || current.Template {
		release()
		return nil, proxmox.ErrGuestState
	}
	terminal, err := client.OpenTerminal(ctx, current)
	if err != nil {
		release()
		return nil, err
	}
	return &proxmoxConsoleStream{Terminal: terminal, release: release}, nil
}

func (a *App) attachProxmoxTerminal(id string, console *proxmoxConsole, stream *proxmoxConsoleStream) {
	if a.mobile != nil {
		a.attachMobileStream(id, stream, func(err error) {
			console.stream = nil
			if err != nil {
				a.setSessionError(id, err.Error())
			} else {
				a.setSessionStatus(id, domain.SessionClosed)
			}
		})
	} else {
		term, err := a.newProxmoxTerminal(id, stream, func(code int) {
			a.update(func() {
				if a.proxmox.consoles[id] == console && console.stream == stream {
					console.stream = nil
					a.setSessionClosed(id, code)
				}
			})
			_ = stream.Close()
		})
		if err != nil {
			console.stream = nil
			go stream.Close()
			a.setSessionError(id, err.Error())
			return
		}
		a.terminals[id] = term
	}
	a.setSessionStatus(id, domain.SessionConnected)
	a.pendingTerminalFocus = id
}

func (a *App) releaseProxmoxTerminal(id string, console *proxmoxConsole) {
	if console.request != nil {
		console.request.cancel()
		console.request = nil
	}
	if console.stream != nil {
		go console.stream.Close()
		console.stream = nil
	}
	if a.mobile != nil {
		a.mobile.close(id)
	}
	if term := a.terminals[id]; term != nil {
		delete(a.terminals, id)
		go term.Close()
	}
}

func (a *App) disconnectProxmoxConsole(id string) {
	if console := a.proxmox.consoles[id]; console != nil {
		delete(a.proxmox.consoles, id)
		a.releaseProxmoxTerminal(id, console)
	}
}

func (a *App) proxmoxConsoleView(c *ui.Context, tab domain.Session, console *proxmoxConsole) {
	ui.Column(c).Fill().MinHeight(0).MinWidth(0).Children(func() {
		ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("LXC terminal")+" · "+a.sessionStatusLabel(tab)).Grow(1).MinWidth(0).SingleLine()
			if tab.Status == domain.SessionClosed && ui.Button(c, a.T("Reconnect")).Height(44).Clicked() {
				a.connectProxmoxTerminal(tab.ID, console)
			}
		})
		if tab.Error != "" {
			ui.Text(c, a.T(tab.Error)).Padding(8, 12).TextColor(c.Theme().Danger)
		}
		connected := tab.Status == domain.SessionConnected
		if a.mobile != nil {
			if terminal := a.mobile.terminals[tab.ID]; terminal != nil {
				a.mobileTerminalView(c, tab.ID, terminal, connected)
			}
		} else if terminal := a.terminals[tab.ID]; terminal != nil {
			view := a.desktopCommandTerminal(c, tab.ID, terminal, nil).Fill()
			a.terminalFocus(view, tab.ID, connected)
		}
	})
}
