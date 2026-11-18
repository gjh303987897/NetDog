//go:build !android && !ios

package app

import (
	"io"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	externalTransport "netcatty/internal/transport/external"
	sshTransport "netcatty/internal/transport/ssh"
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
		a.watchTerminalExtensions(id, term)
		a.setSessionStatus(id, domain.SessionConnected)
	})
}

func (a *App) createLocalTerminal(id string) {
	options := a.terminalOptions(id)
	options.OnTitle = func(title string) {
		a.update(func() {
			a.renameSession(id, title)
		})
	}
	options.OnExit = func(code int) {
		a.update(func() {
			a.setSessionClosed(id, code)
		})
	}
	term, err := terminal.New(options)
	if err != nil {
		a.setSessionError(id, err.Error())
		return
	}
	a.setSessionStatus(id, domain.SessionConnected)
	a.terminals[id] = term
	a.watchTerminalExtensions(id, term)
}

func (a *App) terminalOptions(id string) terminal.Options {
	theme := terminal.LightTheme()
	if a.Dark {
		theme = terminal.DarkTheme()
	}
	return terminal.Options{
		Theme:      theme,
		DarkTheme:  terminal.DarkTheme(),
		Font:       terminal.Font{Size: a.Settings.TerminalFontSize},
		Scrollback: a.Settings.ScrollbackLines * 200,
		Env:        []string{"NETCATTY_SESSION=" + id},
		OnNotify:   func(title, body string) { a.terminalPluginNotification(id, title, body) },
	}
}

func (a *App) attachDesktopTerminal(id string, conn io.ReadWriteCloser) {
	options := a.terminalOptions(id)
	options.Conn = conn
	options.OnTitle = func(title string) {
		a.update(func() { a.renameSession(id, title) })
	}
	options.OnExit = func(code int) {
		a.update(func() {
			a.setSessionClosed(id, code)
		})
	}
	term, err := terminal.New(options)
	if err != nil {
		_ = conn.Close()
		a.setSessionError(id, err.Error())
		return
	}
	a.terminals[id] = term
	a.watchTerminalExtensions(id, term)
	if ssh, ok := conn.(*sshTransport.Conn); ok {
		a.sessionConns[id] = ssh
	}
	a.setSessionStatus(id, domain.SessionConnected)
}
