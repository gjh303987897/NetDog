//go:build android || ios

package app

import "github.com/egoist/mygo/ui"

func (a *App) desktopCommandTerminal(c *ui.Context, _ string, term desktopTerminal, _ *ui.Rect) ui.Element {
	return desktopTerminalView(c, term)
}
