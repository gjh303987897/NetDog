package app

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/plugins"
	"netcatty/internal/plugins/builtin"
	"netcatty/sdk/plugin"
)

var terminalLensIDs = [...]string{builtin.GitStatusID, builtin.DockerPSID}

type terminalLensView struct {
	pluginID string
	token    string
	node     *pluginNode
	open     bool
}

type lensObservation struct {
	id    string
	epoch uint64
}

type lensObserver struct {
	stop     <-chan struct{}
	epochs   [len(terminalLensIDs)]uint64
	snapshot []byte
	locale   string
}

func (observer *lensObserver) observe(a *App, manager *plugins.Manager, extra *terminalExtension, id string, history []byte, epochs [len(terminalLensIDs)]uint64) {
	if len(history) > plugin.MaxLensSnapshot {
		history = history[len(history)-plugin.MaxLensSnapshot:]
		for len(history) > 0 && !utf8.RuneStart(history[0]) {
			history = history[1:]
		}
	}
	locale := a.Locale()
	switch strings.ToLower(locale) {
	case "zh", "zh-cn", "zh-sg", "zh-hans":
		locale = "zh-Hans"
	}
	previous := observer.epochs
	changed := !bytes.Equal(observer.snapshot, history) || observer.locale != locale
	observer.epochs = epochs
	if changed {
		observer.snapshot, observer.locale = bytes.Clone(history), locale
	}
	// Ignore active typing and streaming output before crossing into WASM.
	// The guests still verify the command, prompt and output together.
	cursor := bytes.TrimSuffix(history, []byte("\r\n"))
	cursor = cursor[bytes.LastIndexByte(cursor, '\n')+1:]
	row := plugin.TerminalText(string(cursor))
	marker := strings.TrimRight(row, " \t")
	last, _ := utf8.DecodeLastRuneInString(marker)
	prompt := marker != row && strings.ContainsRune("$#>%❯➜", last)
	for i, epoch := range epochs {
		// An enabled plugin starts observing new output after the current
		// snapshot when it has previously run in this terminal.
		if epoch == 0 || (previous[i] != 0 && previous[i] != epoch) ||
			(!changed && previous[i] == epoch) || !prompt {
			continue
		}
		observer.inspect(a, manager, extra, id, history, locale, lensObservation{terminalLensIDs[i], epoch})
	}
	// Preserve the last nonzero epoch while a plugin is stopped so a later
	// restart does not reopen a result that arrived when it was disabled.
	for i, epoch := range observer.epochs {
		if epoch == 0 {
			observer.epochs[i] = previous[i]
		}
	}
}

func (observer *lensObserver) inspect(a *App, manager *plugins.Manager, extra *terminalExtension, id string, history []byte, locale string, observation lensObservation) {
	raw, err := manager.Call(observation.id, "terminal.snapshot", map[string]any{
		"text": string(history), "locale": locale,
	}, 5*time.Second)
	if err != nil {
		return
	}
	var result struct {
		Token string          `json:"token"`
		View  json.RawMessage `json:"view"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Token == "" {
		return
	}
	node, err := decodeExtensionView(result.View)
	if err != nil || node == nil {
		return
	}
	a.update(func() {
		if a.terminalExtensions[id] != extra || extra.stop != observer.stop ||
			a.Plugins != manager || manager.DefaultEpoch(observation.id) != observation.epoch {
			return
		}
		current := extra.lens
		open := true
		if current != nil && current.pluginID == observation.id && current.token == result.Token {
			open = current.open
		}
		extra.lens = &terminalLensView{observation.id, result.Token, node, open}
	})
}

func (a *App) lensFor(extra *terminalExtension) *terminalLensView {
	if extra.lens == nil || !a.defaultPluginActive(extra.lens.pluginID) {
		return nil
	}
	return extra.lens
}

func (view *terminalLensView) title() string {
	if view.pluginID == builtin.GitStatusID {
		return "git status"
	}
	return "docker ps"
}

func (a *App) terminalLensButton(c *ui.Context, extra *terminalExtension) {
	view := a.lensFor(extra)
	if view == nil {
		return
	}
	label := a.T("Show Lens")
	if view.open {
		label = a.T("Hide Lens")
	}
	if ui.Button(c, "Lens").Label(label).Tooltip(label).Shrink(0).KeepFocus().Clicked() {
		view.open = !view.open
	}
}

func (a *App) terminalLensPanel(c *ui.Context, id string, extra *terminalExtension) {
	view := a.lensFor(extra)
	if view == nil || !view.open || (extra.MarkdownAuto && extra.MarkdownOpen) {
		return
	}
	panel := ui.Column(c.Key("terminal-lens-" + id)).FillWidth().MaxHeightPercent(48).Shrink(1).
		Padding(10).Gap(6).Background(c.Theme().Surface)
	a.panelIntro(c, panel)
	panel.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, view.title()).Bold().SingleLine().Grow(1).MinWidth(0)
			label := a.T("Hide Lens")
			if ui.ButtonBase(c).Label(label).Tooltip(label).KeepFocus().Size(26, 26).Radius(4).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				view.open = false
			}
		})
		ui.Scroll(c).Label(view.title()).FillWidth().Height(180).Shrink(1).Children(func() {
			a.pluginViewNode(c, view.pluginID, view.node, 0)
		})
	})
}
