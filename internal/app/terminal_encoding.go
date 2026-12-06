package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/terminalencoding"
)

var terminalEncodingChoices = [...]domain.TerminalEncoding{
	domain.TerminalUTF8, domain.TerminalGB18030, domain.TerminalGBK, domain.TerminalBig5,
	domain.TerminalShiftJIS, domain.TerminalEUCKR, domain.TerminalWindows1252,
}

func (a *App) terminalEncodingSelection(id string) *terminalencoding.Selection {
	if selection := a.terminalEncodings[id]; selection != nil {
		return selection
	}
	session, _ := a.session(id)
	selection := &terminalencoding.Selection{}
	selection.Set(session.Encoding)
	a.terminalEncodings[id] = selection
	return selection
}

func (a *App) canChangeTerminalEncoding(session domain.Session) bool {
	if !session.IsTerminal() {
		return false
	}
	if a.terminalEncodings[session.ID] != nil {
		return true
	}
	host, found := a.hostForSession(session)
	if !found {
		return false
	}
	switch host.Protocol {
	case domain.ProtocolSSH:
		return true
	case domain.ProtocolLocal:
		// The Windows pseudoconsole uses UTF-8 regardless of the console
		// application's code page.
		return a.mobile == nil && runtime.GOOS != "windows"
	case domain.ProtocolTelnet, domain.ProtocolSerial:
		return a.mobile == nil
	default:
		return false
	}
}

func (a *App) terminalEncodingMenu(menu *ui.Menu, id string) {
	session, ok := a.session(id)
	if !ok || !a.canChangeTerminalEncoding(session) {
		return
	}
	current := session.Encoding.Normalized()
	menu.Submenu(a.T("Character encoding"), func(choices *ui.Menu) {
		for _, value := range terminalEncodingChoices {
			label := value.Label()
			if choices.Item(label).ID("terminal-encoding-"+label).Radio(value == current).Chosen() && value != current {
				a.setTerminalEncoding(id, value)
			}
		}
	}).ID("terminal-encoding").Subtitle(current.Label())
}

func (a *App) setTerminalEncoding(id string, value domain.TerminalEncoding) {
	value = value.Normalized()
	for i, session := range a.Sessions {
		if session.ID != id || !a.canChangeTerminalEncoding(session) || session.Encoding == value {
			continue
		}
		a.Sessions[i].Encoding = value
		if err := a.persist(); err != nil {
			a.Sessions[i].Encoding = session.Encoding
			a.setNotice(notificationError, i18n.M("Could not save the terminal encoding."))
			return
		}
		if selection := a.terminalEncodings[id]; selection != nil {
			selection.Set(value)
		}
		return
	}
}
