//go:build !android && !ios

package app

import (
	"io"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminalhints"
	"netdog/internal/terminaloutput"
	externalTransport "netdog/internal/transport/external"
)

func desktopTerminalView(c *ui.Context, term desktopTerminal) ui.Element {
	return terminal.View(c, term.(*terminal.Terminal))
}

func (a *App) newFileManagerTerminal(id string, conn io.ReadWriteCloser) (desktopTerminal, error) {
	options := a.terminalOptions(id)
	options.Conn, options.OnNotify = conn, nil
	options.Env, options.Scrollback = nil, -1
	term, err := terminal.New(options)
	if err != nil {
		return nil, err
	}
	return term, nil
}

func (a *App) newProxmoxTerminal(id string, conn io.ReadWriteCloser, ended func(int)) (desktopTerminal, error) {
	options := a.terminalOptions(id)
	options.Conn, options.OnNotify, options.Env = conn, nil, nil
	options.OnExit = ended
	term, err := terminal.New(options)
	if err != nil {
		return nil, err
	}
	return term, nil
}

func (a *App) openExternalSession(id string, host domain.Host, protocol domain.Protocol) {
	var command externalTransport.Command
	var err error
	if protocol == domain.ProtocolMosh {
		command, err = externalTransport.BuildMosh(host)
	} else {
		command, err = externalTransport.BuildET(host)
	}
	if err != nil {
		a.update(func() { a.setSessionError(id, err.Error()) })
		return
	}
	a.update(func() {
		if _, exists := a.session(id); !exists {
			return
		}
		options := a.terminalOptions(id)
		options.Command = append([]string{command.Path}, command.Args...)
		options.OnTitle = func(title string) { a.update(func() { a.renameSession(id, title) }) }
		options.OnExit = func(code int) { a.update(func() { a.setSessionClosed(id, code) }) }
		term, err := terminal.New(options)
		if err != nil {
			a.setSessionError(id, err.Error())
			return
		}
		a.terminals[id] = term
		a.watchTerminalExtensions(id, term, func() []terminaloutput.ScreenRow { return terminalScreenRows(term) })
		a.setSessionStatus(id, domain.SessionConnected)
	})
}

func (a *App) createLocalTerminal(id string) {
	options := a.terminalOptions(id)
	session, _ := a.session(id)
	if a.canChangeTerminalEncoding(session) {
		options.WrapIO = a.terminalEncodingSelection(id).Wrap
	}
	highlight := a.newTerminalHighlight(id, session.HostID, a.terminalLogRules(session.HostID), true)
	options.OnNotify = func(title, body string) {
		if title == terminalhints.Notification {
			if highlight.output.Notify(body) {
				a.refresh()
			}
		} else {
			a.terminalOutputNotification(id, title, body)
		}
	}
	options.OnTitle = func(title string) {
		a.update(func() {
			a.renameSession(id, title)
		})
	}
	options.OnExit = func(code int) {
		a.update(func() {
			highlight.output.Reset()
			a.setSessionClosed(id, code)
		})
	}
	term, err := terminal.New(options)
	if err != nil {
		delete(a.terminalHighlights, id)
		a.setSessionError(id, err.Error())
		return
	}
	a.setSessionStatus(id, domain.SessionConnected)
	a.terminals[id] = term
	a.watchTerminalExtensions(id, term, func() []terminaloutput.ScreenRow { return terminalScreenRows(term) })
	a.watchLocalTerminalHighlights(id, term, highlight)
}

var (
	desktopTerminalLight = terminal.LightTheme()
	desktopTerminalDark  = terminal.DarkTheme()
)

func (a *App) terminalOptions(id string) terminal.Options {
	return terminal.Options{
		Theme:      desktopTerminalLight,
		DarkTheme:  desktopTerminalDark,
		Font:       terminal.Font{Family: terminalFontFamily(a.Settings.TerminalFont), Size: a.Settings.TerminalFontSize},
		Scrollback: a.Settings.ScrollbackLines * 200,
		Env:        []string{"NETDOG_SESSION=" + id},
		OnNotify:   func(title, body string) { a.terminalOutputNotification(id, title, body) },
	}
}

func (a *App) attachDesktopTerminal(id string, conn io.ReadWriteCloser) bool {
	options := a.terminalOptions(id)
	options.Conn = conn
	// SSH handles encoding at each connection so a reconnect starts with
	// fresh decoders and the output observer sees the same text as the VT.
	if _, ssh := conn.(*sshPTY); !ssh {
		options.WrapIO = a.terminalEncodingSelection(id).Wrap
	}
	options.OnTitle = func(title string) {
		a.update(func() { a.renameSession(id, title) })
	}
	options.OnExit = func(code int) {
		a.update(func() {
			if _, ssh := conn.(*sshPTY); !ssh {
				a.setSessionClosed(id, code)
			}
		})
	}
	term, err := terminal.New(options)
	if err != nil {
		go conn.Close()
		a.setSessionError(id, err.Error())
		return false
	}
	a.terminals[id] = term
	a.watchTerminalExtensions(id, term, func() []terminaloutput.ScreenRow { return terminalScreenRows(term) })
	return true
}
