//go:build android || ios

package app

import (
	"errors"
	"io"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func (a *App) createLocalTerminal(id string) {
	a.setSessionError(id, a.T("Mobile devices support SSH connections only."))
}

func (a *App) openExternalSession(id string, _ domain.Host, _ domain.Protocol) {
	a.update(func() { a.setSessionError(id, a.T("Mobile devices support SSH connections only.")) })
}

func (a *App) attachDesktopTerminal(id string, conn io.ReadWriteCloser) bool {
	go conn.Close()
	a.setSessionError(id, a.T("Mobile devices support SSH connections only."))
	return false
}

func (a *App) newFileManagerTerminal(string, io.ReadWriteCloser) (desktopTerminal, error) {
	return nil, errors.ErrUnsupported
}

func desktopTerminalView(c *ui.Context, _ desktopTerminal) ui.Element {
	return ui.Box(c)
}
