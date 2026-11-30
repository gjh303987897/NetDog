package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
)

func (a *App) terminalOutputLens(extra *terminalExtension) *terminalLensView {
	if extra.lens != nil && a.Settings.TerminalCommandOutputEnabled(extra.lens.Command) {
		return extra.lens
	}
	return nil
}

func (a *App) terminalOutputFFmpeg(extra *terminalExtension) *terminaloutput.FFmpegState {
	if a.Settings.TerminalCommandOutputEnabled(terminaloutput.FFmpegCommand) {
		return extra.FFmpeg
	}
	return nil
}

func (a *App) formattedTerminalOutput(id string) *terminalExtension {
	extra := a.terminalExtensions[id]
	if a.Settings.TerminalOutputDisabled || extra == nil || extra.rawOutput {
		return nil
	}
	lens := a.terminalOutputLens(extra)
	if a.terminalOutputFFmpeg(extra) != nil && !extra.FFmpegDismissed || lens != nil && lens.open {
		return extra
	}
	return nil
}

// Keep the real terminal laid out at its normal size and focused while the
// formatted result takes over the viewport. Its PTY, scrollback and input
// method remain available without remounting the terminal.
func (a *App) terminalOutputView(c *ui.Context, id string, terminalView func(*ui.Context) ui.Element, restoreFocus func()) {
	extra := a.formattedTerminalOutput(id)
	ui.Box(c.Key("terminal-output-" + id)).Fill().MinWidth(0).MinHeight(0).Clip().Children(func() {
		terminal := terminalView(c.Key("original"))
		if extra == nil {
			return
		}
		terminal.ObserveInput(func(event ui.InputEvent) { a.observeFormattedTerminalInput(id, event) })
		a.formattedTerminalView(c, id, extra, restoreFocus)
	})
}

func (a *App) formattedTerminalView(c *ui.Context, id string, extra *terminalExtension, restoreFocus func()) {
	progress := a.terminalOutputFFmpeg(extra)
	if extra.FFmpegDismissed {
		progress = nil
	}
	title := "FFmpeg"
	resultKey := "ffmpeg-progress"
	if progress == nil {
		title = extra.lens.Title
		resultKey = extra.lens.Token
	}
	background := c.Theme().Surface.Alpha(1)
	surface := ui.Column(c.Key("formatted")).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(1).
		Clip().Background(background).Padding(12).Gap(10).Label(a.T("Formatted terminal output")).Role(ui.RoleGroup).KeepFocus()
	if a.mobile == nil {
		surface.ObserveInput(func(event ui.InputEvent) {
			if event.Kind == ui.InputPointerDown && event.Button == 0 {
				unlock := a.lockStateIfNeeded()
				defer unlock()
				if a.Active != id {
					a.requestPaneFocus(id)
				}
			}
		})
	}
	surface.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			ui.Text(c, title).Bold().FontSize(15).Grow(1).MinWidth(0).SingleLine()
			if ui.Button(c, a.T("Show original terminal")).KeepFocus().Clicked() {
				a.dismissFormattedResult(extra)
				restoreFocus()
			}
		})
		ui.Scroll(c).Label(title).Grow(1).MinHeight(0).FillWidth().Children(func() {
			result := ui.Column(c.Key(resultKey)).FillWidth().Padding(10).Gap(8).Radius(6).Border(1, c.Theme().Border)
			introPose(c, result, ui.Pose{Y: 5, Fade: 0.22}, 150*time.Millisecond)
			result.Children(func() {
				if progress != nil {
					a.ffmpegProgress(c, *progress)
				} else {
					a.terminalLensResult(c, extra.lens.Lens)
				}
			})
		})
	})
}

func (a *App) dismissFormattedResult(extra *terminalExtension) {
	if a.terminalOutputFFmpeg(extra) != nil {
		extra.FFmpegDismissed = true
	}
	if lens := a.terminalOutputLens(extra); lens != nil {
		lens.open = false
	}
}

func (a *App) dismissFormattedTerminalOutput(id string) {
	if extra := a.formattedTerminalOutput(id); extra != nil {
		a.dismissFormattedResult(extra)
	}
}

// Observe the real terminal without consuming or re-encoding its input.
func (a *App) observeFormattedTerminalInput(id string, event ui.InputEvent) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	extra := a.formattedTerminalOutput(id)
	if extra == nil {
		return
	}
	switch event.Kind {
	case ui.InputKeyDown:
		// MyGo reports lone modifiers with KeyUnknown. An IME's committed
		// text arrives separately, even when the originating key is unknown.
		if event.Key == ui.KeyUnknown {
			return
		}
		platform := a.windowPlatform
		if a.mobile != nil {
			platform = "android"
			if a.mobile.apple {
				platform = "darwin"
			}
		}
		for _, binding := range domain.EffectiveShortcuts(a.Settings.Shortcuts, platform) {
			mods, key := shortcutKey(binding)
			if event.Key == key && event.Mods == mods {
				return
			}
		}
	case ui.InputText, ui.InputCompose:
		if event.Text == "" {
			return
		}
	case ui.InputCommand:
		if event.Text != "paste" && event.Text != "pasteAndMatchStyle" {
			return
		}
	default:
		return
	}
	a.dismissFormattedResult(extra)
}
