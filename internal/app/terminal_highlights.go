package app

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"netdog/internal/terminalhints"
)

type terminalHighlight struct {
	output         *terminalhints.Output
	hostID         string
	logRules       string
	logsEnabled    bool
	composerOpen   bool
	focusComposer  bool
	showLogHistory bool
	showSetup      bool
	shell          string
	composer       editor.State
	history        []string
	composerAction ui.Key
	suggestion     string
	suggestionFor  string
}

func (a *App) terminalLogRules(hostID string) string {
	for _, host := range a.Hosts {
		if host.ID == hostID {
			return host.TerminalLogRules
		}
	}
	return ""
}

func (a *App) newTerminalHighlight(id, hostID, rules string, local bool) *terminalHighlight {
	shell := "bash"
	if local {
		switch a.windowPlatform {
		case "darwin":
			shell = "zsh"
		case "windows":
			shell = "powershell"
		}
	}
	highlight := &terminalHighlight{
		output: terminalhints.NewOutput(), hostID: hostID, logRules: rules, shell: shell,
		logsEnabled: !a.Settings.TerminalEnhancementsDisabled && !a.Settings.TerminalLogDisabled,
	}
	highlight.output.ConfigureLogs(highlight.logsEnabled, rules)
	a.terminalHighlights[id] = highlight
	return highlight
}

func (a *App) configureTerminalHighlights() {
	enabled := !a.Settings.TerminalEnhancementsDisabled && !a.Settings.TerminalLogDisabled
	for _, highlight := range a.terminalHighlights {
		rules := a.terminalLogRules(highlight.hostID)
		if rules != highlight.logRules || enabled != highlight.logsEnabled {
			highlight.logRules, highlight.logsEnabled = rules, enabled
			highlight.output.ConfigureLogs(enabled, rules)
			if !enabled {
				highlight.showLogHistory = false
			}
		}
	}
}

// Desktop local shells are owned by MyGo. Sample only the visible, focused
// local session to avoid formatting the history of every terminal on a timer.
func (a *App) watchLocalTerminalHighlights(id string, term desktopTerminal, highlight *terminalHighlight) {
	go func() {
		timer := time.NewTicker(750 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-term.Done():
				return
			case <-timer.C:
			}
			a.stateMu.Lock()
			current := a.terminalHighlights[id] == highlight
			scan := current && highlight.logsEnabled && a.Active == id && a.Section == SectionHosts &&
				a.activeTool == "" && !a.hostEditor && !a.sftpOpen && !a.markdownReplacesTerminal(id)
			a.stateMu.Unlock()
			if !current {
				return
			}
			if scan && highlight.output.ObserveText(term.Text()) {
				a.refresh()
			}
		}
	}()
}

func (a *App) terminalHighlightSettings(c *ui.Context) {
	toggle := func(key string, disabled *bool, available bool) {
		label, on := a.T(key), !*disabled
		ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Switch(c, &on).Label(label).Disabled(!available).Changed() {
				*disabled = !on
				a.configureTerminalHighlights()
				_ = a.persist()
			}
			ui.Text(c, label)
		})
	}
	toggle("Enhanced terminal rendering", &a.Settings.TerminalEnhancementsDisabled, true)
	enabled := !a.Settings.TerminalEnhancementsDisabled
	toggle("Highlight terminal logs", &a.Settings.TerminalLogDisabled, enabled)
	toggle("Show command results", &a.Settings.TerminalStatusDisabled, enabled)
}

func (a *App) terminalHostLogSettings(c *ui.Context) {
	ui.Column(c.Key("terminal-log-rules")).FillWidth().Gap(4).Children(func() {
		label := a.T("Terminal log rules")
		ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.TextArea(c, &a.hostDraft.TerminalLogRules).Label(label).Lines(2, 4).FillWidth().
			Placeholder("timeout\n/HTTP [45][0-9]{2}/")
		ui.Text(c, a.T("Enter a keyword or /regular expression/ on each line.")).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (a *App) terminalHighlightButton(c *ui.Context, id string) {
	highlight := a.terminalHighlights[id]
	if a.Settings.TerminalEnhancementsDisabled || highlight == nil {
		return
	}
	label := a.T("Terminal hints")
	if ui.Button(c.Key("terminal-hints"), "✦").Label(label).Tooltip(label).Height(40).Shrink(0).KeepFocus().
		Disabled(highlight.output.AlternateScreen()).Clicked() {
		a.toggleTerminalComposer(id, highlight)
		c.Invalidate()
	}
}

func (a *App) terminalHighlightMenu(m *ui.Menu, id string) {
	highlight := a.terminalHighlights[id]
	if a.Settings.TerminalEnhancementsDisabled || highlight == nil || a.markdownReplacesTerminal(id) {
		return
	}
	if m.Item(a.T("Terminal hints")).ID("terminal-hints").Checked(highlight.composerOpen).
		Disabled(highlight.output.AlternateScreen()).Chosen() {
		a.SelectSession(id)
		a.toggleTerminalComposer(id, highlight)
	}
}

func (a *App) toggleTerminalComposer(id string, highlight *terminalHighlight) {
	if highlight.composerOpen {
		a.closeTerminalComposer(id, highlight)
		return
	}
	highlight.composerOpen, highlight.focusComposer = true, true
	a.Active = id
	a.pendingTerminalFocus, a.pendingToolFocus, a.activeTool = "", "", ""
}

func (a *App) terminalHighlightView(c *ui.Context, id string, connected, mobile bool, send func(string)) {
	highlight := a.terminalHighlights[id]
	if a.Settings.TerminalEnhancementsDisabled || highlight == nil {
		return
	}
	state := highlight.output.State()
	command := state.Command
	showCommand := !a.Settings.TerminalStatusDisabled && (command.Running || command.Finished)
	showLogs := highlight.logsEnabled && len(state.Logs) > 0
	if state.Alternate || !showCommand && !showLogs && !highlight.composerOpen {
		return
	}
	ui.Column(c.Key("terminal-hints-area")).FillWidth().MinWidth(0).Shrink(0).
		Background(c.Theme().Surface).Children(func() {
		if showCommand || showLogs {
			ui.Row(c).FillWidth().Padding(4, 8).Gap(8).AlignItems(ui.Center).Children(func() {
				if showCommand {
					a.terminalCommandResult(c, command)
				}
				if showLogs {
					label := a.T("Log highlights")
					if ui.Button(c, label).FontSize(11).KeepFocus().Shrink(0).Clicked() {
						highlight.showLogHistory = !highlight.showLogHistory
					}
					renderTerminalLog(c, state.Logs[len(state.Logs)-1], false)
				}
			})
		}
		if showLogs && highlight.showLogHistory {
			ui.Scroll(c.Key("recent-log-highlights")).Label(a.T("Recent log highlights")).
				FillWidth().Height(100).Children(func() {
				ui.Column(c).FillWidth().Padding(6, 8).Gap(4).Children(func() {
					for i := len(state.Logs) - 1; i >= 0; i-- {
						renderTerminalLog(c, state.Logs[i], true)
					}
				})
			})
		}
		if highlight.composerOpen {
			a.terminalComposer(c, id, highlight, state, connected, mobile, send)
		}
	})
}

func (a *App) closeTerminalComposer(id string, highlight *terminalHighlight) {
	highlight.composerOpen, highlight.showSetup = false, false
	highlight.composerAction = ui.KeyUnknown
	a.requestPaneFocus(id)
	if a.mobile != nil && !a.mobile.apple {
		if term := a.mobile.terminals[id]; term != nil {
			term.focusInput = true
		}
	}
}

func (a *App) terminalCommandResult(c *ui.Context, command terminalhints.Command) {
	tone, label := c.Theme().Accent, a.T("Command running…")
	if command.Finished {
		elapsed := command.Duration.Round(time.Millisecond).String()
		if command.Duration >= time.Second {
			elapsed = command.Duration.Round(time.Second / 10).String()
		}
		tone, label = c.Theme().Success, a.T("Command completed · %s", elapsed)
		if command.Failed {
			tone, label = c.Theme().Danger, a.T("Command failed · %s", elapsed)
			if command.HasExitCode {
				label = a.T("Exit code %d · %s", command.ExitCode, elapsed)
			}
		}
	}
	ui.Text(c, label).FontSize(11).SingleLine().TextColor(tone).MinWidth(0)
}

func renderTerminalLog(c *ui.Context, entry terminalhints.Log, expanded bool) {
	color := c.Theme().Accent
	switch entry.Level {
	case terminalhints.Error:
		color = c.Theme().Danger
	case terminalhints.Warning:
		color = c.Theme().Warning
	}
	prefix, mark, suffix := entry.Line[:entry.Start], entry.Line[entry.Start:entry.End], entry.Line[entry.End:]
	view := ui.RichText(c, ui.Span{Text: prefix}, ui.Span{Text: mark, Color: color, Weight: 700}, ui.Span{Text: suffix}).
		Font("monospace").FontSize(11).MinWidth(0)
	if expanded {
		view.Selectable().FillWidth()
	} else {
		view.SingleLine().Clip().Grow(1)
	}
}

const maxTerminalCommand = 4096

func validTerminalCommand(command string) bool {
	return len(command) <= maxTerminalCommand && strings.TrimSpace(command) != "" &&
		utf8.ValidString(command) && strings.IndexFunc(command, unicode.IsControl) == -1
}

func (highlight *terminalHighlight) commandSuggestion(command string) string {
	if strings.TrimSpace(command) == "" || len(command) > maxTerminalCommand {
		return ""
	}
	for _, previous := range slices.Backward(highlight.history) {
		if suffix, ok := strings.CutPrefix(previous, command); ok && suffix != "" {
			return suffix
		}
	}
	return ""
}

func (highlight *terminalHighlight) rememberCommand(command string) {
	// A leading space requests an entry excluded from the app's suggestions.
	if strings.HasPrefix(command, " ") {
		return
	}
	highlight.history = slices.DeleteFunc(highlight.history, func(previous string) bool { return command == previous })
	if len(highlight.history) >= 50 {
		highlight.history = slices.Delete(highlight.history, 0, 1)
	}
	highlight.history = append(highlight.history, command)
}

func (a *App) terminalComposer(c *ui.Context, id string, highlight *terminalHighlight, state terminalhints.State, connected, mobile bool, send func(string)) {
	st := &highlight.composer
	if st.Buffer == nil {
		st.Buffer = editor.NewBuffer("")
		st.NoAutoClose, st.NoFolding, st.NoScrollbars = true, true, true
		st.NoActiveLine, st.NoScrollPastEnd = true, true
	}
	language := editor.LanguageFor("command.sh")
	if highlight.shell == "powershell" {
		language = powerShellLanguage
	}
	if st.Buffer.Language() != language {
		st.Buffer.SetLanguage(language)
	}
	st.Label, st.Placeholder = a.T("Compose command"), a.T("Type a shell command")
	services := c.Services()
	st.OnInput = func(event ui.InputEvent) bool {
		if event.Kind != ui.InputKeyDown || event.Mods != 0 ||
			(event.Key != ui.KeyEnter && event.Key != ui.KeyEscape) {
			return false
		}
		if !event.Repeat {
			highlight.composerAction = event.Key
			services.Invalidate()
		}
		return true
	}
	action := highlight.composerAction
	highlight.composerAction = ui.KeyUnknown
	if action == ui.KeyEscape {
		a.closeTerminalComposer(id, highlight)
		c.Invalidate()
		return
	}

	command := st.Buffer.String()
	valid := validTerminalCommand(command)
	ready := connected && state.AtPrompt
	selection := st.Selection()
	suggestion := ""
	if valid && selection.Anchor == len(command) && selection.Head == len(command) {
		suggestion = highlight.commandSuggestion(command)
	}
	if suggestion != highlight.suggestion || (suggestion != "" && command != highlight.suggestionFor) {
		st.SetSuggestion(len(command), suggestion)
		highlight.suggestion, highlight.suggestionFor = suggestion, command
	}

	ui.Column(c.Key("terminal-command-editor")).FillWidth().Padding(4, 8, 7, 8).Gap(4).Children(func() {
		height := float32(30)
		if mobile {
			height = 44
		}
		input := editor.View(c.Key("command"), st).FillWidth().Height(height).Radius(5).Border(1, c.Theme().Border)
		if highlight.focusComposer {
			input.Focus()
			highlight.focusComposer = false
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			run := ui.Button(c.Key("run-command"), a.T("Run command")).Height(height).KeepFocus().Disabled(!valid || !ready).Clicked()
			copyCommand := false
			if !ready {
				copyCommand = ui.Button(c.Key("copy-command"), a.T("Copy command")).Height(height).KeepFocus().Disabled(!valid).Clicked()
			}
			submit := valid && ready && (run || action == ui.KeyEnter) && highlight.output.ClaimPrompt()
			if submit || copyCommand {
				if copyCommand {
					c.WriteClipboard(command)
				} else {
					send(command)
				}
				highlight.rememberCommand(command)
				st.Buffer.Reset("")
				st.SetSuggestion(0, "")
				highlight.suggestion, highlight.suggestionFor = "", ""
				a.closeTerminalComposer(id, highlight)
				c.Invalidate()
				return
			}
			if suggestion != "" && ui.Button(c.Key("accept-suggestion"), a.T("Accept suggestion")).Height(height).KeepFocus().Clicked() {
				st.Insert(suggestion)
				input.Focus()
			}
			if ui.Button(c.Key("shell-integration"), a.T("Shell integration")).Height(height).KeepFocus().Clicked() {
				highlight.showSetup = !highlight.showSetup
			}
		})
		if !connected {
			ui.Text(c, a.T("The terminal is disconnected.")).TextColor(c.Theme().TextMuted).FontSize(11)
		} else if !state.HasShellMarks {
			ui.Text(c, a.T("Set up shell integration to run commands here.")).TextColor(c.Theme().TextMuted).FontSize(11)
		} else if !ready {
			ui.Text(c, a.T("Waiting for the shell prompt.")).TextColor(c.Theme().TextMuted).FontSize(11)
		}
		if command != "" && !valid && strings.TrimSpace(command) != "" {
			ui.Text(c, a.T("Enter a single line of up to 4096 bytes.")).TextColor(c.Theme().Danger).FontSize(11)
		}
		if highlight.showSetup {
			a.terminalShellSetup(c, highlight, height)
		}
	})
}

func (a *App) terminalShellSetup(c *ui.Context, highlight *terminalHighlight, height float32) {
	ui.Column(c.Key("shell-integration")).FillWidth().Gap(4).Children(func() {
		ui.Text(c, a.T("Paste the setup into the shell on this machine to enable command results.")).FontSize(11).TextColor(c.Theme().TextMuted)
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			a.selectValue(c, &highlight.shell, []string{"bash", "zsh", "fish", "powershell"},
				[]string{"Bash 5+", "Zsh", "Fish", "PowerShell"}, "Select shell").Grow(1).MinWidth(0).Height(height)
			if ui.Button(c, a.T("Copy shell setup")).Height(height).KeepFocus().Clicked() {
				c.WriteClipboard(terminalhints.Setup(highlight.shell))
			}
		})
	})
}
