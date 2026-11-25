package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/transport/remotedesktop"
)

type desktopControls struct {
	zoom, panX, panY      float32
	area, picture         ui.Rect
	width, height         int
	keys                  map[desktopKeyID]remotedesktop.Input
	buttons               uint8
	remoteX, remoteY      int
	focused, panning      bool
	panMoved              bool
	lastX, lastY          float32
	keyboard, keyboardNew bool
	rightClick            bool
	touchRight            bool
	text                  string
}

type desktopKeyID struct {
	code ui.KeyCode
	key  ui.Key
}

func (s *desktopControls) resetInput() {
	clear(s.keys)
	s.buttons = 0
	s.focused, s.panning, s.panMoved, s.touchRight = false, false, false, false
}

func (s *desktopControls) releaseInput(send func(remotedesktop.Input)) {
	for button := range 3 {
		if s.buttons&(1<<button) != 0 {
			send(remotedesktop.Input{Kind: remotedesktop.Click, X: s.remoteX, Y: s.remoteY, Button: button})
		}
	}
	for _, key := range s.keys {
		if key.Keysym < 0xffe1 || key.Keysym > 0xffee {
			key.Down = false
			send(key)
		}
	}
	for _, key := range s.keys {
		if key.Keysym >= 0xffe1 && key.Keysym <= 0xffee {
			key.Down = false
			send(key)
		}
	}
	s.resetInput()
}

func (s *desktopControls) fit() {
	s.zoom, s.panX, s.panY = 1, 0, 0
	s.layout()
}

func (s *desktopControls) layout() {
	if s.width <= 0 || s.height <= 0 || s.area.W <= 0 || s.area.H <= 0 {
		s.picture = ui.Rect{}
		return
	}
	fit := min(s.area.W/float32(s.width), s.area.H/float32(s.height))
	w, h := float32(s.width)*fit*s.zoom, float32(s.height)*fit*s.zoom
	xMax, yMax := max(0, (w-s.area.W)/2), max(0, (h-s.area.H)/2)
	s.panX = min(xMax, max(-xMax, s.panX))
	s.panY = min(yMax, max(-yMax, s.panY))
	s.picture = ui.Rect{X: (s.area.W-w)/2 + s.panX, Y: (s.area.H-h)/2 + s.panY, W: w, H: h}
}

func (s *desktopControls) zoomAt(scale, x, y float32) {
	if !(scale > 0) {
		return
	}
	before := s.picture
	s.zoom = max(1, min(5, s.zoom*scale))
	s.layout()
	if before.W > 0 && before.H > 0 {
		s.panX += x - (s.picture.X + (x-before.X)*s.picture.W/before.W)
		s.panY += y - (s.picture.Y + (y-before.Y)*s.picture.H/before.H)
		s.layout()
	}
}

func (s *desktopControls) point(x, y float32) (int, int, bool) {
	p := s.picture
	if p.W <= 0 || p.H <= 0 {
		return 0, 0, false
	}
	inside := x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
	rx := int((x - p.X) * float32(s.width) / p.W)
	ry := int((y - p.Y) * float32(s.height) / p.H)
	return max(0, min(s.width-1, rx)), max(0, min(s.height-1, ry)), inside
}

func (a *App) desktopImmersive() bool {
	d := a.remoteDesktops[a.Active]
	return d != nil && d.fullscreen && a.desktopInFocus(a.Active)
}

func (a *App) desktopInFocus(id string) bool {
	return id == a.Active && a.Section == SectionHosts && !a.hostEditor && !a.keyEditor && !a.sftpOpen &&
		(a.mobile == nil || a.mobile.page == mobileSessions)
}

func (a *App) releaseInactiveDesktopInput() {
	for id, d := range a.remoteDesktops {
		if !a.desktopInFocus(id) {
			d.controls.releaseInput(d.send)
			a.exitDesktopFullScreen(d)
		}
	}
}

func (a *App) remoteDesktopView(c *ui.Context, session domain.Session) {
	d := a.remoteDesktops[session.ID]
	if d == nil {
		return
	}
	controls := &d.controls
	connected := session.Status == domain.SessionConnected
	if frame := d.run.frames.Swap(nil); frame != nil {
		if d.bitmap == nil {
			d.bitmap = ui.NewBitmap(frame)
		} else {
			d.bitmap.Update(frame)
		}
		if controls.width != frame.Rect.Dx() || controls.height != frame.Rect.Dy() {
			controls.width, controls.height = frame.Rect.Dx(), frame.Rect.Dy()
			controls.fit()
		}
	}
	root := ui.Column(c.Key("remote-desktop")).Fill().MinHeight(0).MinWidth(0)
	if a.mobile == nil {
		a.terminalShortcuts(c, root)
	}
	root.Children(func() {
		a.remoteDesktopToolbar(c, session, d)
		if !connected || d.bitmap == nil {
			ui.Column(c).Fill().MinHeight(0).Center().Gap(9).Padding(12).Children(func() {
				ui.Icon(c, iconDesktop).FontSize(28).TextColor(c.Theme().TextMuted)
				status := a.sessionStatusLabel(session)
				if connected {
					status = a.T("Waiting for a desktop image…")
				}
				ui.Text(c, status).Bold()
				if session.Error != "" {
					ui.Text(c, a.T(session.Error)).TextColor(c.Theme().Danger).TextAlign(ui.Center).MaxWidth(560)
				}
			})
			return
		}
		ui.Box(c.Key("remote-desktop-image")).FillWidth().Grow(1).MinHeight(0).Clip().Background(ui.RGB(12, 14, 18)).Children(func() {
			surface := ui.Box(c.Key("screen")).Fill().Focusable().FocusRingOffset(-2).
				Role(ui.RoleGroup).Label(a.T("Remote desktop screen"))
			if controls.focused && !surface.Focused() {
				controls.releaseInput(d.send)
			}
			controls.focused = surface.Focused()
			if a.pendingTerminalFocus == session.ID {
				surface.Focus(ui.FocusOptions{PreventScroll: true})
				a.pendingTerminalFocus = ""
			}
			services := c.Services()
			surface.HandleInput(func(event ui.InputEvent) bool {
				return d.handleInput(event, session.Desktop, services.ReadClipboard)
			})
			if _, _, pressed := surface.PressedPointer(); pressed && !controls.keyboard {
				surface.Focus(ui.FocusOptions{PreventScroll: true})
			}
			bitmap := d.bitmap
			surface.Draw(func(p *ui.Painter, bounds ui.Rect) {
				controls.area = ui.Rect{W: bounds.W, H: bounds.H}
				controls.layout()
				picture := controls.picture
				picture.X, picture.Y = bounds.X+picture.X, bounds.Y+picture.Y
				p.ImageRegion(bitmap, ui.Rect{}, picture, ui.ImageOptions{})
			})
		})
		if controls.keyboard {
			a.desktopKeyboard(c, d)
		}
	})
}

func (a *App) remoteDesktopToolbar(c *ui.Context, session domain.Session, d *remoteDesktop) {
	style := c.Theme()
	controls := &d.controls
	height := float32(32)
	if a.mobile != nil {
		height = 44
	}
	ui.Row(c.Key("remote-desktop-toolbar")).FillWidth().Wrap().Gap(6).Padding(6, 10).
		AlignItems(ui.Center).Background(style.Surface).Children(func() {
		label := strings.ToUpper(string(session.Desktop))
		if session.Desktop == domain.DesktopProxmox {
			label = "Proxmox VE"
		}
		if d.bitmap != nil && session.Status == domain.SessionConnected {
			label = fmt.Sprintf("%s · %d × %d", label, controls.width, controls.height)
		}
		ui.Text(c, label).Grow(1).MinWidth(60).FontSize(12).TextColor(style.TextMuted)
		if session.Status == domain.SessionClosed && ui.Button(c, a.T("Reconnect")).Height(height).Clicked() {
			a.connectRemoteDesktop(session.ID, d)
			return
		}
		fullscreenLabel := "Full screen"
		if d.fullscreen {
			fullscreenLabel = "Exit full screen"
		}
		if ui.Button(c, a.T(fullscreenLabel)).Height(height).Clicked() {
			a.toggleDesktopFullScreen(session.ID, d)
		}
		if d.fullscreen && ui.Button(c, a.T("Close session")).Height(height).Clicked() {
			a.CloseSession(session.ID)
			return
		}
		if session.Status != domain.SessionConnected || d.bitmap == nil {
			return
		}
		ui.PopoverMenuButton(c, a.T("Zoom"), func(menu *ui.Menu) {
			if menu.Item(a.T("Fit to window")).Chosen() {
				controls.fit()
			}
			if menu.Item(a.T("Zoom in")).Chosen() {
				controls.zoomAt(1.4, controls.area.W/2, controls.area.H/2)
			}
			if menu.Item(a.T("Zoom out")).Chosen() {
				controls.zoomAt(1/1.4, controls.area.W/2, controls.area.H/2)
			}
		}).Height(height)
		if ui.Button(c, a.T("Keyboard")).Height(height).Clicked() {
			controls.keyboard = !controls.keyboard
			controls.keyboardNew = controls.keyboard
			if !controls.keyboard {
				controls.text = ""
				a.pendingTerminalFocus = session.ID
			}
		}
		if a.mobile != nil {
			right := ui.Button(c, a.T("Right click")).Height(height)
			if controls.rightClick {
				right.Background(style.Selection)
			}
			if right.Clicked() {
				controls.rightClick = !controls.rightClick
			}
		}
		if ui.Button(c, "Ctrl+Alt+Del").Height(height).Clicked() {
			for _, key := range []ui.KeyCode{ui.CodeControlLeft, ui.CodeAltLeft, ui.CodeDelete} {
				d.send(desktopPhysicalKey(ui.InputEvent{Code: key, Kind: ui.InputKeyDown}))
			}
			for _, key := range []ui.KeyCode{ui.CodeDelete, ui.CodeAltLeft, ui.CodeControlLeft} {
				d.send(desktopPhysicalKey(ui.InputEvent{Code: key, Kind: ui.InputKeyUp}))
			}
		}
	})
}

func (a *App) desktopKeyboard(c *ui.Context, d *remoteDesktop) {
	controls := &d.controls
	ui.Row(c).FillWidth().Padding(6, 10).Gap(6).Children(func() {
		input := ui.TextInput(c, &controls.text).Grow(1).MinWidth(0).
			Label(a.T("Remote keyboard text")).Placeholder(a.T("Type text to send")).Height(44).
			Autocorrect(false).Capitalize(ui.CapitalizeNone)
		if controls.keyboardNew {
			input.Focus(ui.FocusOptions{PreventScroll: true})
			controls.keyboardNew = false
		}
		if ui.Button(c, a.T("Send")).Height(44).Clicked() || input.Shortcut(0, ui.KeyEnter) {
			if text := desktopText(controls.text); text.Text != "" {
				d.send(text)
			}
			controls.text = ""
			input.Focus(ui.FocusOptions{PreventScroll: true})
		}
		ui.PopoverMenuButton(c, a.T("Keys"), func(menu *ui.Menu) {
			for _, item := range []struct {
				label string
				key   ui.KeyCode
			}{
				{"Enter", ui.CodeEnter}, {"Escape", ui.CodeEscape}, {"Tab", ui.CodeTab}, {"Backspace", ui.CodeBackspace},
				{"↑", ui.CodeArrowUp}, {"↓", ui.CodeArrowDown}, {"←", ui.CodeArrowLeft}, {"→", ui.CodeArrowRight},
			} {
				if menu.Item(a.T(item.label)).Chosen() {
					d.send(desktopPhysicalKey(ui.InputEvent{Code: item.key, Kind: ui.InputKeyDown}))
					d.send(desktopPhysicalKey(ui.InputEvent{Code: item.key, Kind: ui.InputKeyUp}))
				}
			}
		}).Height(44)
	})
}

func desktopText(text string) remotedesktop.Input {
	var bounded strings.Builder
	for _, char := range strings.ReplaceAll(text, "\r\n", "\n") {
		if char < 32 && char != '\n' && char != '\r' && char != '\t' || char == 127 {
			continue
		}
		if bounded.Len()+utf8.RuneLen(char) > 4096 {
			break
		}
		bounded.WriteRune(char)
	}
	return remotedesktop.Input{Kind: remotedesktop.Text, Text: bounded.String()}
}

func (d *remoteDesktop) handleInput(event ui.InputEvent, protocol domain.Protocol, readClipboard func() string) bool {
	s := &d.controls
	x, y, inside := s.point(event.X, event.Y)
	s.remoteX, s.remoteY = x, y
	pointer := remotedesktop.Input{X: x, Y: y, Button: event.Button}
	switch event.Kind {
	case ui.InputZoom:
		s.zoomAt(event.Scale, event.X, event.Y)
	case ui.InputPointerDown:
		if !inside || event.Button < 0 || event.Button > 2 {
			return false
		}
		if event.Pointer == ui.PointerTouch && s.rightClick {
			s.rightClick, s.touchRight = false, true
			pointer.Button = 1
		} else if s.zoom > 1 && (event.Mods&ui.Alt != 0 || event.Pointer == ui.PointerTouch) {
			s.panning, s.panMoved, s.lastX, s.lastY = true, false, event.X, event.Y
			return true
		}
		pointer.Kind, pointer.Down = remotedesktop.Click, true
		s.buttons |= 1 << pointer.Button
		d.send(pointer)
	case ui.InputPointerUp:
		if s.touchRight {
			s.touchRight = false
			pointer.Button = 1
		}
		if s.panning {
			s.panning = false
			if event.Canceled || s.panMoved || !inside {
				return true
			}
			buttonDown := pointer
			buttonDown.Kind, buttonDown.Down = remotedesktop.Click, true
			d.send(buttonDown)
		} else if pointer.Button < 0 || pointer.Button > 2 || s.buttons&(1<<pointer.Button) == 0 {
			return false
		}
		s.buttons &^= 1 << pointer.Button
		pointer.Kind = remotedesktop.Click
		d.send(pointer)
	case ui.InputPointerMove:
		if s.panning {
			if !s.panMoved && event.X-s.lastX < 4 && s.lastX-event.X < 4 && event.Y-s.lastY < 4 && s.lastY-event.Y < 4 {
				return true
			}
			s.panMoved = true
			s.panX += event.X - s.lastX
			s.panY += event.Y - s.lastY
			s.lastX, s.lastY = event.X, event.Y
			s.layout()
			return true
		}
		if inside || event.Button >= 0 {
			pointer.Kind = remotedesktop.Move
			d.send(pointer)
		}
	case ui.InputScroll:
		if event.Mods&(ui.Ctrl|ui.Super) != 0 {
			if event.DY < 0 {
				s.zoomAt(1.2, event.X, event.Y)
			} else if event.DY > 0 {
				s.zoomAt(1/1.2, event.X, event.Y)
			}
			return true
		}
		if inside && event.DY != 0 && !event.Momentum {
			pointer.Kind, pointer.Wheel = remotedesktop.Scroll, 1
			if event.DY < 0 {
				pointer.Wheel = -1
			}
			d.send(pointer)
		}
	case ui.InputKeyDown, ui.InputKeyUp:
		id := desktopKeyID{code: event.Code}
		if id.code == ui.CodeUnknown {
			id.key = event.Key
		}
		if event.Kind == ui.InputKeyUp {
			if key, ok := s.keys[id]; ok {
				key.Down = false
				d.send(key)
				delete(s.keys, id)
				return true
			}
			return false
		}
		key := desktopPhysicalKey(event)
		if protocol == domain.ProtocolRDP && key.Scancode == 0 || protocol != domain.ProtocolRDP && key.Keysym == 0 {
			return false
		}
		if s.keys == nil {
			s.keys = make(map[desktopKeyID]remotedesktop.Input)
		}
		if held, ok := s.keys[id]; ok {
			if len(d.run.input) >= cap(d.run.input)/2 {
				return true
			}
			key = held
		} else {
			s.keys[id] = key
		}
		d.send(key)
	case ui.InputCommand:
		if event.Text != "paste" || readClipboard == nil {
			return false
		}
		if text := desktopText(readClipboard()); text.Text != "" {
			d.send(text)
		}
	default:
		return false
	}
	return true
}
