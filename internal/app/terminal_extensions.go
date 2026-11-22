package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/plugins/builtin"
	sftptransport "netdog/internal/transport/sftp"
)

type terminalExtension struct {
	stop            chan struct{}
	FFmpeg          *pluginNode
	FFmpegDismissed bool
	MarkdownOpen    bool
	MarkdownPath    string
	MarkdownName    string
	Markdown        *pluginNode
	MarkdownAuto    bool
	markdownToken   string
	Error           string
	Loading         bool
	loadVersion     uint64
	cancel          context.CancelFunc
	lens            *terminalLensView
}

func (a *App) extension(id string) *terminalExtension {
	if a.terminalExtensions[id] == nil {
		a.terminalExtensions[id] = &terminalExtension{}
	}
	return a.terminalExtensions[id]
}

func (a *App) defaultPluginActive(id string) bool {
	return a.Plugins != nil && a.Plugins.DefaultActive(id)
}

func decodeExtensionView(raw []byte) (*pluginNode, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var node pluginNode
	if err := json.Unmarshal(raw, &node); err != nil {
		return nil, err
	}
	if count, err := validatePluginNode(&node, 0); err != nil {
		return nil, err
	} else if count > maxPluginViewNodes {
		return nil, fmt.Errorf("view has too many nodes")
	}
	return &node, nil
}

// The public MyGo terminal keeps PTY ownership. Observe bounded history snapshots
// without intercepting keystrokes, removing logs or rerunning user commands.
func (a *App) watchTerminalExtensions(id string, term desktopTerminal) {
	if a.Plugins == nil || !a.Plugins.HasDefaults() {
		return
	}
	manager := a.Plugins
	extra := a.extension(id)
	if extra.stop != nil {
		close(extra.stop)
	}
	stop := make(chan struct{})
	extra.stop = stop
	extra.lens = nil
	go func() {
		timer := time.NewTicker(350 * time.Millisecond)
		defer timer.Stop()
		defer func() {
			_, _ = manager.Call(builtin.FFmpegID, "session.close", map[string]any{"session": id}, time.Second)
		}()
		var last []byte
		lastLocale := ""
		var lastEpoch uint64
		var lastMarkdown []byte
		var markdownEpoch uint64
		lens := lensObserver{stop: stop}
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
			case <-term.Done():
				return
			}
			ffmpegActive := manager.DefaultActive(builtin.FFmpegID)
			markdownActive := manager.DefaultActive(builtin.MarkdownID)
			lensEpochs := [len(terminalLensIDs)]uint64{}
			lensActive := false
			for i, pluginID := range terminalLensIDs {
				lensEpochs[i] = manager.DefaultEpoch(pluginID)
				lensActive = lensActive || lensEpochs[i] != 0
			}
			if !ffmpegActive && !markdownActive && !lensActive {
				last = nil
				lastMarkdown = nil
				continue
			}
			history := term.History()
			if lensActive {
				lens.observe(a, manager, extra, id, history, lensEpochs)
			}
			if markdownActive {
				markdownHistory := history
				if len(markdownHistory) > builtin.MaxText+(64<<10) {
					markdownHistory = markdownHistory[len(markdownHistory)-(builtin.MaxText+(64<<10)):]
					for len(markdownHistory) > 0 && !utf8.RuneStart(markdownHistory[0]) {
						markdownHistory = markdownHistory[1:]
					}
				}
				epoch := manager.DefaultEpoch(builtin.MarkdownID)
				// Restarting a plugin establishes a new baseline, so enabling it
				// does not reopen a cat that ran while it was disabled.
				restarted := markdownEpoch != 0 && markdownEpoch != epoch
				if !restarted && (!bytes.Equal(markdownHistory, lastMarkdown) || markdownEpoch != epoch) {
					a.observeMarkdownSnapshot(id, term, markdownHistory, epoch)
				}
				lastMarkdown = bytes.Clone(markdownHistory)
				markdownEpoch = epoch
			} else {
				lastMarkdown = nil
			}
			if !ffmpegActive {
				last = nil
				continue
			}
			if len(history) > 64<<10 {
				history = history[len(history)-(64<<10):]
			}
			locale := a.Locale()
			epoch := manager.DefaultEpoch(builtin.FFmpegID)
			if bytes.Equal(history, last) && locale == lastLocale && epoch == lastEpoch {
				continue
			}
			last = bytes.Clone(history)
			lastLocale = locale
			lastEpoch = epoch
			raw, err := manager.Call(builtin.FFmpegID, "terminal.snapshot",
				map[string]any{"session": id, "text": string(history), "locale": locale}, 5*time.Second)
			if err != nil {
				continue
			}
			node, err := decodeExtensionView(raw)
			if err != nil {
				continue
			}
			a.update(func() {
				if a.terminals[id] == term && a.Plugins == manager && manager.DefaultActive(builtin.FFmpegID) && manager.DefaultEpoch(builtin.FFmpegID) == epoch {
					current := a.extension(id)
					if current.FFmpeg == nil || node == nil {
						current.FFmpegDismissed = false
					}
					current.FFmpeg = node
				}
			})
		}
	}()
}

func (a *App) observeMarkdownSnapshot(id string, term desktopTerminal, history []byte, epoch uint64) {
	a.stateMu.Lock()
	manager := a.Plugins
	extra := a.terminalExtensions[id]
	var version uint64
	if extra != nil {
		version = extra.loadVersion
	}
	a.stateMu.Unlock()
	if extra == nil || manager == nil {
		return
	}
	raw, err := manager.Call(builtin.MarkdownID, "terminal.snapshot", map[string]any{"text": string(history)}, 5*time.Second)
	if err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return
	}
	var result struct {
		Token string          `json:"token"`
		Name  string          `json:"name"`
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
		current := a.terminalExtensions[id]
		if a.terminals[id] != term || a.Plugins != manager || current != extra ||
			current.loadVersion != version || current.markdownToken == result.Token ||
			!manager.DefaultActive(builtin.MarkdownID) || manager.DefaultEpoch(builtin.MarkdownID) != epoch {
			return
		}
		if current.cancel != nil {
			current.cancel()
		}
		current.loadVersion++
		current.markdownToken = result.Token
		current.MarkdownAuto, current.MarkdownOpen = true, true
		current.MarkdownName, current.Markdown = result.Name, node
		current.Loading, current.Error = false, ""
		// Background sessions may update their previews without taking focus.
	})
}

func (a *App) closeTerminalExtensions(id string) {
	if extra := a.terminalExtensions[id]; extra != nil {
		if extra.stop != nil {
			close(extra.stop)
		}
		if extra.cancel != nil {
			extra.cancel()
		}
		delete(a.terminalExtensions, id)
	}
}

func (a *App) clearDefaultPluginViews(pluginID string) {
	for _, extra := range a.terminalExtensions {
		switch pluginID {
		case builtin.FFmpegID:
			extra.FFmpeg = nil
			extra.FFmpegDismissed = false
		case builtin.MarkdownID:
			if extra.cancel != nil {
				extra.cancel()
			}
			extra.loadVersion++
			extra.MarkdownOpen = false
			extra.Markdown = nil
			extra.MarkdownAuto = false
			extra.markdownToken = ""
			extra.Loading = false
		case builtin.GitStatusID, builtin.DockerPSID:
			if extra.lens != nil && extra.lens.pluginID == pluginID {
				extra.lens = nil
			}
		}
	}
}

// PreviewMarkdownText receives only content explicitly supplied by the user/CLI
// or by this session's OSC notification. It does not resolve file paths.
func (a *App) PreviewMarkdownText(id, name, text string) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	return a.previewMarkdownText(id, name, text)
}

func (a *App) previewMarkdownText(id, name, text string) error {
	if !a.defaultPluginActive(builtin.MarkdownID) {
		return fmt.Errorf("Markdown preview plugin is disabled.")
	}
	if _, ok := a.session(id); !ok {
		return fmt.Errorf("Terminal session no longer exists.")
	}
	if len(text) > builtin.MaxText || !utf8.ValidString(text) {
		return fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB.")
	}
	raw, err := a.Plugins.Call(builtin.MarkdownID, "document.preview", map[string]any{"text": text}, 5*time.Second)
	if err != nil {
		return err
	}
	node, err := decodeExtensionView(raw)
	if err != nil {
		return err
	}
	extra := a.extension(id)
	if extra.cancel != nil {
		extra.cancel()
	}
	extra.loadVersion++
	extra.MarkdownOpen, extra.Loading, extra.Error = true, false, ""
	extra.MarkdownName, extra.Markdown = name, node
	extra.MarkdownAuto = false
	a.Section = SectionHosts
	a.Active = id
	a.refresh()
	return nil
}

func (a *App) terminalPluginNotification(id, title, body string) {
	if (title != "netdog.markdown" && title != "netcatty.markdown") || len(body) > base64.StdEncoding.EncodedLen(builtin.MaxText) {
		return
	}
	data, err := base64.StdEncoding.DecodeString(body)
	if err != nil || !utf8.Valid(data) {
		return
	}
	a.update(func() { _ = a.previewMarkdownText(id, "Markdown", string(data)) })
}

func (a *App) OpenMarkdownFile(id, file string) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.openMarkdownFile(id, file)
}

func (a *App) openMarkdownFile(id, file string) {
	if !a.defaultPluginActive(builtin.MarkdownID) {
		return
	}
	session, ok := a.session(id)
	if !ok {
		return
	}
	extra := a.extension(id)
	if extra.cancel != nil {
		extra.cancel()
	}
	extra.loadVersion++
	version := extra.loadVersion
	extra.MarkdownOpen, extra.Loading, extra.Error = true, true, ""
	extra.MarkdownAuto = false
	extra.MarkdownPath = file
	base := ""
	if term := a.terminals[id]; term != nil {
		base = term.Dir()
	}
	var route []domain.Host
	if !session.Local {
		for _, host := range a.Hosts {
			if host.ID == session.HostID {
				var err error
				route, err = a.sshRoute(host)
				if err != nil {
					extra.Loading = false
					extra.Error = err.Error()
					return
				}
				break
			}
		}
		if len(route) == 0 {
			extra.Loading = false
			extra.Error = "Markdown file access needs a local or SSH session."
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	extra.cancel = cancel
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	go func() {
		defer cancel()
		text, name, err := a.readMarkdownFile(ctx, session.Local, file, base, route, known, verify)
		a.update(func() {
			current := a.terminalExtensions[id]
			if current != extra || current.loadVersion != version || !a.defaultPluginActive(builtin.MarkdownID) {
				return
			}
			current.Loading = false
			if err != nil {
				current.Error = err.Error()
				return
			}
			if err := a.previewMarkdownText(id, name, text); err != nil {
				current.Error = err.Error()
			}
		})
	}()
}

func (a *App) readMarkdownFile(ctx context.Context, local bool, file, base string, route []domain.Host, known string, verify bool) (string, string, error) {
	if strings.TrimSpace(file) == "" {
		return "", "", fmt.Errorf("Choose a Markdown file.")
	}
	var data []byte
	var err error
	if local {
		if file == "~" || strings.HasPrefix(file, "~/") || strings.HasPrefix(file, `~\`) {
			home, e := os.UserHomeDir()
			if e != nil {
				return "", "", e
			}
			file = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(file[1:], "/"), `\`))
		}
		if !filepath.IsAbs(file) {
			if base == "" {
				base, err = os.UserHomeDir()
				if err != nil {
					return "", "", err
				}
			}
			file = filepath.Join(base, file)
		}
		info, e := os.Stat(file)
		if e != nil {
			return "", "", e
		}
		if !info.Mode().IsRegular() || info.Size() > builtin.MaxText {
			return "", "", fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB.")
		}
		f, e := os.Open(file)
		if e != nil {
			return "", "", e
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, builtin.MaxText+1))
	} else {
		client, e := sftptransport.DialRouteWithApproval(ctx, route, known, verify, a.approveHostKey)
		if e != nil {
			return "", "", e
		}
		defer client.Close()
		stop := context.AfterFunc(ctx, func() { _ = client.Close() })
		defer stop()
		if !path.IsAbs(file) {
			if base == "" || strings.HasPrefix(file, "~/") {
				base, e = client.Home()
				if e != nil {
					return "", "", e
				}
			}
			file = path.Join(base, strings.TrimPrefix(file, "~/"))
		}
		data, err = client.Read(file, builtin.MaxText+1)
	}
	if err != nil {
		return "", "", err
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if len(data) > builtin.MaxText || !utf8.Valid(data) {
		return "", "", fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB.")
	}
	return string(data), filepath.Base(file), nil
}

func (a *App) chooseMarkdownFile(id string) {
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.Window, Title: a.T("Open Markdown"),
			Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md", "markdown", "mdown", "txt"}}}})
		if err == nil && len(files) > 0 {
			a.update(func() { a.openMarkdownFile(id, files[0]) })
		}
	}()
}

func (a *App) hideMarkdownPreview(extra *terminalExtension) {
	extra.MarkdownOpen = false
	if extra.cancel != nil {
		extra.cancel()
	}
	extra.loadVersion++
	extra.Loading = false
}

func (a *App) terminalPluginButtons(c *ui.Context, id string, compact bool) {
	extra := a.terminalExtensions[id]
	if extra == nil {
		return
	}
	a.terminalLensButton(c, extra)
	if a.defaultPluginActive(builtin.FFmpegID) && extra.FFmpeg != nil {
		label := a.T("Hide FFmpeg progress")
		if extra.FFmpegDismissed {
			label = a.T("Show FFmpeg progress")
		}
		if ui.Button(c, "FFmpeg").Label(label).Tooltip(label).Shrink(0).Clicked() {
			extra.FFmpegDismissed = !extra.FFmpegDismissed
		}
	}
	if a.defaultPluginActive(builtin.MarkdownID) && (extra.Markdown != nil || extra.MarkdownOpen) {
		label := a.T("Show rendered Markdown")
		if extra.MarkdownOpen {
			label = a.T("Show original terminal")
		}
		clicked := false
		if compact {
			clicked = ui.ButtonBase(c).Label(label).Tooltip(label).Size(26, 26).Shrink(0).Radius(4).Children(func() {
				ui.Icon(c, iconFile).FontSize(14)
			}).Clicked()
		} else {
			clicked = ui.Button(c, a.T("Markdown")).Label(label).Tooltip(label).Shrink(0).Clicked()
		}
		if clicked {
			if extra.MarkdownOpen {
				a.hideMarkdownPreview(extra)
			} else {
				extra.MarkdownOpen = true
			}
		}
	}
}

func (a *App) terminalExtensionViews(c *ui.Context, id string, compact bool) {
	extra := a.terminalExtensions[id]
	if extra == nil {
		return
	}
	a.terminalLensPanel(c, id, extra)
	if a.defaultPluginActive(builtin.FFmpegID) && extra.FFmpeg != nil && !extra.FFmpegDismissed {
		panel := ui.Column(c.Key("ffmpeg-" + id)).FillWidth().Padding(12).Gap(6).Background(c.Theme().Surface)
		a.panelIntro(c, panel)
		panel.Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "ffmpeg-log").FontSize(11).TextColor(c.Theme().Accent).Grow(1)
				if ui.Button(c, a.T("Dismiss")).Label(a.T("Dismiss FFmpeg progress")).Clicked() {
					extra.FFmpegDismissed = true
				}
			})
			a.pluginViewNode(c, builtin.FFmpegID, extra.FFmpeg, 0)
		})
	}
	if !extra.MarkdownOpen || !a.defaultPluginActive(builtin.MarkdownID) {
		return
	}
	panel := ui.Column(c.Key("markdown-" + id)).FillWidth().Gap(6).Padding(10).Background(c.Theme().Surface)
	if extra.MarkdownAuto {
		panel.Grow(1)
	} else {
		panel.MaxHeightPercent(55).Shrink(1)
	}
	a.panelIntro(c, panel)
	panel.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			title := "markdown-preview"
			if compact {
				title = "Markdown"
			}
			ui.Text(c, title).Bold().SingleLine().Shrink(1)
			if extra.MarkdownName != "" {
				ui.Text(c, extra.MarkdownName).FontSize(11).Grow(1).Shrink(1).SingleLine()
			} else {
				ui.Spacer(c)
			}
			closePreview := false
			if extra.MarkdownAuto {
				closePreview = ui.Button(c, a.T("Show original terminal")).Clicked()
			} else if compact {
				closePreview = ui.ButtonBase(c).Label(a.T("Close preview")).Tooltip(a.T("Close preview")).Size(26, 26).Radius(4).Children(func() {
					ui.Icon(c, iconClose).FontSize(12)
				}).Clicked()
			} else {
				closePreview = ui.Button(c, a.T("Close preview")).Clicked()
			}
			if closePreview {
				a.hideMarkdownPreview(extra)
			}
		})
		if extra.MarkdownAuto {
			ui.Scroll(c).Label(a.T("Markdown document")).Fill().Children(func() {
				a.pluginViewNode(c, builtin.MarkdownID, extra.Markdown, 0)
			})
			return
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c, &extra.MarkdownPath).Label(a.T("Markdown file path")).Placeholder(a.T("Markdown file path")).Grow(1)
			if session, ok := a.session(id); ok && session.Local {
				chooseFile := false
				if compact {
					chooseFile = ui.ButtonBase(c).Label(a.T("Choose file")).Tooltip(a.T("Choose file")).Size(26, 26).Radius(4).Children(func() {
						ui.Icon(c, iconFolderClosed).FontSize(14)
					}).Clicked()
				} else {
					chooseFile = ui.Button(c, a.T("Choose file")).Clicked()
				}
				if chooseFile {
					a.chooseMarkdownFile(id)
				}
			}
			if ui.Button(c, a.T("Open preview")).Disabled(extra.Loading).Clicked() {
				a.OpenMarkdownFile(id, extra.MarkdownPath)
			}
		})
		if extra.Loading {
			ui.Text(c, a.T("Loading Markdown…")).FontSize(12)
		}
		if extra.Error != "" {
			ui.Text(c, a.T(extra.Error)).FontSize(12).TextColor(c.Theme().Danger)
		}
		if extra.Markdown != nil {
			ui.Scroll(c).Label(a.T("Markdown document")).Height(280).Shrink(1).Children(func() { a.pluginViewNode(c, builtin.MarkdownID, extra.Markdown, 0) })
		}
	})
}
