package app

import (
	"bytes"
	"context"
	"encoding/base64"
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
	"github.com/egoist/mygo/ui/markdown"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
	sftptransport "netdog/internal/transport/sftp"
)

const maxMarkdownPreview = 256 << 10

type terminalExtension struct {
	rawOutput       bool
	stop            chan struct{}
	source          outputTerminal
	FFmpeg          *terminaloutput.FFmpegState
	FFmpegDismissed bool
	MarkdownOpen    bool
	MarkdownPath    string
	MarkdownName    string
	Markdown        *string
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

type outputTerminal interface {
	History() []byte
	Done() <-chan struct{}
}

func (a *App) watchTerminalExtensions(id string, term outputTerminal) {
	extra := a.extension(id)
	extra.source = term
	if a.Settings.TerminalOutputDisabled {
		return
	}
	a.startTerminalOutputObserver(id, extra, nil)
}

// Observe bounded history without changing shell input, output or commands.
func (a *App) startTerminalOutputObserver(id string, extra *terminalExtension, baseline []byte) {
	if extra.stop != nil {
		close(extra.stop)
	}
	stop, term := make(chan struct{}), extra.source
	extra.stop = stop
	go func() {
		timer := time.NewTicker(350 * time.Millisecond)
		defer timer.Stop()
		last := baseline
		var ffmpeg terminaloutput.FFmpegState
		var ffmpegVisible bool
		var lastLens string
		if len(baseline) > 0 {
			if lens := terminaloutput.InspectLens(string(baseline)); lens != nil {
				lastLens = lens.Token
			}
		}
		for {
			select {
			case <-stop:
				return
			case <-term.Done():
				a.update(func() {
					if a.terminalExtensions[id] == extra && extra.stop == stop {
						extra.FFmpeg, extra.FFmpegDismissed = nil, false
					}
				})
				return
			case <-timer.C:
			}
			history := terminaloutput.Tail(term.History(), terminaloutput.MaxSnapshot)
			if bytes.Equal(history, last) {
				continue
			}
			last = bytes.Clone(history)
			if len(history) == 0 {
				continue
			}
			snapshot := string(history)
			lens := terminaloutput.InspectLens(snapshot)
			ffmpeg.Observe(snapshot)
			var progress *terminaloutput.FFmpegState
			if ffmpeg.Active() {
				state := ffmpeg
				progress = &state
			}
			if lens != nil {
				if lens.Token == lastLens {
					lens = nil
				} else {
					lastLens = lens.Token
				}
			}
			shouldUpdate := ffmpegVisible || progress != nil || lens != nil
			ffmpegVisible = progress != nil
			if !shouldUpdate {
				continue
			}
			a.update(func() {
				if a.terminalExtensions[id] != extra || extra.stop != stop || a.Settings.TerminalOutputDisabled {
					return
				}
				if extra.FFmpeg == nil || progress == nil {
					extra.FFmpegDismissed = false
				}
				extra.FFmpeg = progress
				if lens != nil {
					extra.lens = &terminalLensView{Lens: lens, open: true}
				}
			})
		}
	}()
}

func (a *App) SetTerminalOutputEnabled(enabled bool) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if enabled == !a.Settings.TerminalOutputDisabled {
		return nil
	}
	a.Settings.TerminalOutputDisabled = !enabled
	for id, extra := range a.terminalExtensions {
		extra.rawOutput = false
		if extra.stop != nil {
			close(extra.stop)
			extra.stop = nil
		}
		a.hideMarkdownPreview(extra)
		extra.Markdown = nil
		extra.MarkdownName, extra.Error = "", ""
		extra.FFmpeg, extra.FFmpegDismissed, extra.lens = nil, false, nil
		if enabled && extra.source != nil {
			baseline := bytes.Clone(terminaloutput.Tail(extra.source.History(), terminaloutput.MaxSnapshot))
			a.startTerminalOutputObserver(id, extra, baseline)
		}
	}
	err := a.persist()
	a.refresh()
	return err
}

func (a *App) toggleTerminalOutput(id string) {
	if a.Settings.TerminalOutputDisabled {
		return
	}
	extra := a.extension(id)
	switch {
	case extra.rawOutput:
		extra.rawOutput = false
	case extra.MarkdownOpen || extra.FFmpeg != nil && !extra.FFmpegDismissed || extra.lens != nil && extra.lens.open:
		extra.rawOutput = true
	case extra.Markdown != nil || extra.FFmpeg != nil || extra.lens != nil:
		// Also restore a result the user hid with its own panel controls.
		extra.MarkdownOpen = extra.Markdown != nil
		extra.FFmpegDismissed = false
		if extra.lens != nil {
			extra.lens.open = true
		}
	default:
		extra.rawOutput = true
	}
}

func (a *App) terminalOutputSetting(c *ui.Context) {
	label := a.T("Show formatted command output")
	enabled := !a.Settings.TerminalOutputDisabled
	ui.Row(c.Key("terminal-formatted-output")).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Switch(c, &enabled).Label(label).Changed() {
			_ = a.SetTerminalOutputEnabled(enabled)
		}
		ui.Text(c, label).Grow(1)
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

// PreviewMarkdownText receives only content explicitly supplied by the user/CLI
// or by this session's OSC notification. It does not resolve file paths.
func (a *App) PreviewMarkdownText(id, name, text string) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	return a.previewMarkdownText(id, name, text)
}

func (a *App) previewMarkdownText(id, name, text string) error {
	if a.Settings.TerminalOutputDisabled {
		return fmt.Errorf("Formatted terminal output is disabled.")
	}
	if session, ok := a.session(id); !ok || !session.IsTerminal() {
		return fmt.Errorf("Terminal session no longer exists.")
	}
	if len(text) > maxMarkdownPreview || !utf8.ValidString(text) {
		return fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB.")
	}
	extra := a.extension(id)
	if extra.cancel != nil {
		extra.cancel()
		extra.cancel = nil
	}
	extra.loadVersion++
	extra.MarkdownOpen, extra.Loading, extra.Error = true, false, ""
	extra.MarkdownName, extra.Markdown = name, &text
	a.Section = SectionHosts
	a.Active = id
	a.refresh()
	return nil
}

func (a *App) terminalOutputNotification(id, title, body string) {
	if (title != "netdog.markdown" && title != "netcatty.markdown") || len(body) > base64.StdEncoding.EncodedLen(maxMarkdownPreview) {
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
	if a.Settings.TerminalOutputDisabled {
		return
	}
	session, ok := a.session(id)
	if !ok || !session.IsTerminal() {
		return
	}
	extra := a.extension(id)
	if extra.cancel != nil {
		extra.cancel()
		extra.cancel = nil
	}
	extra.loadVersion++
	version := extra.loadVersion
	extra.MarkdownOpen, extra.Loading, extra.Error = true, true, ""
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
			if current != extra || current.loadVersion != version || a.Settings.TerminalOutputDisabled {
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
		if !info.Mode().IsRegular() || info.Size() > maxMarkdownPreview {
			return "", "", fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB.")
		}
		f, e := os.Open(file)
		if e != nil {
			return "", "", e
		}
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, maxMarkdownPreview+1))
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
		data, err = client.Read(file, maxMarkdownPreview+1)
	}
	if err != nil {
		return "", "", err
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	if len(data) > maxMarkdownPreview || !utf8.Valid(data) {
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
		extra.cancel = nil
	}
	extra.loadVersion++
	extra.Loading = false
}

func (a *App) terminalOutputMenu(m *ui.Menu, id string) {
	extra := a.terminalExtensions[id]
	if extra == nil || a.Settings.TerminalOutputDisabled {
		return
	}
	if extra.rawOutput {
		if m.Item(a.T("Show formatted command output")).ID("show-formatted-output").Chosen() {
			a.SelectSession(id)
			a.toggleTerminalOutput(id)
		}
		return
	}
	a.terminalLensMenu(m, id, extra)
	if extra.FFmpeg != nil {
		label := "Hide FFmpeg progress"
		if extra.FFmpegDismissed {
			label = "Show FFmpeg progress"
		}
		if m.Item(a.T(label)).ID(label).Chosen() {
			a.SelectSession(id)
			extra.FFmpegDismissed = !extra.FFmpegDismissed
		}
	}
	if extra.Markdown != nil || extra.MarkdownOpen {
		label := "Show rendered Markdown"
		if extra.MarkdownOpen {
			label = "Show original terminal"
		}
		if m.Item(a.T(label)).ID(label).Chosen() {
			a.SelectSession(id)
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
	if extra == nil || extra.rawOutput || a.Settings.TerminalOutputDisabled {
		return
	}
	a.terminalLensPanel(c, id, extra)
	if extra.FFmpeg != nil && !extra.FFmpegDismissed {
		panel := ui.Column(c.Key("ffmpeg-" + id)).FillWidth().Padding(12).Gap(6).Background(c.Theme().Surface)
		a.panelIntro(c, panel)
		panel.Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, "FFmpeg").FontSize(11).TextColor(c.Theme().Accent).Grow(1)
				if ui.Button(c, a.T("Dismiss")).Label(a.T("Dismiss FFmpeg progress")).Clicked() {
					extra.FFmpegDismissed = true
				}
			})
			a.ffmpegProgress(c, *extra.FFmpeg)
		})
	}
	if !extra.MarkdownOpen {
		return
	}
	panel := ui.Column(c.Key("markdown-" + id)).FillWidth().MaxHeightPercent(55).Shrink(1).Gap(6).Padding(10).Background(c.Theme().Surface)
	a.panelIntro(c, panel)
	panel.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Markdown").Bold().SingleLine().Shrink(1)
			if extra.MarkdownName != "" {
				ui.Text(c, extra.MarkdownName).FontSize(11).Grow(1).Shrink(1).SingleLine()
			} else {
				ui.Spacer(c)
			}
			closePreview := false
			if compact {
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
			ui.Scroll(c).Label(a.T("Markdown document")).Height(280).Shrink(1).Children(func() {
				markdown.View(c, *extra.Markdown, &a.terminalMarkdownOptions).FillWidth()
			})
		}
	})
}

func terminalClock(n float64) string {
	n = min(n, 999999*3600)
	return fmt.Sprintf("%02d:%02d:%02d", int(n)/3600, int(n)/60%60, int(n)%60)
}

func (a *App) ffmpegProgress(c *ui.Context, progress terminaloutput.FFmpegState) {
	title := a.T("Encoding")
	if progress.Duration > 0 {
		title += fmt.Sprintf(" · ≈%.1f%%", progress.Fraction()*100)
	}
	ui.Text(c, title).FontSize(12).Selectable()
	if progress.Duration > 0 {
		ui.Progress(c, progress.Fraction()).FillWidth()
	} else {
		ui.Spinner(c).Label(a.T("Waiting for duration"))
	}
	metrics := []string{a.T("Media time") + ": " + terminalClock(progress.Time)}
	if progress.Duration > 0 {
		metrics = append(metrics, a.T("Duration")+": "+terminalClock(progress.Duration))
	}
	if progress.Speed > 0 {
		metrics = append(metrics, fmt.Sprintf("%s: %.2fx", a.T("Speed"), progress.Speed))
		if progress.Duration > progress.Time {
			metrics = append(metrics, a.T("Estimated remaining")+": "+terminalClock((progress.Duration-progress.Time)/progress.Speed))
		}
	}
	for _, metric := range []struct{ key, value string }{{"Frames", progress.Frame}, {"FPS", progress.FPS}, {"Size", progress.Size}, {"Bitrate", progress.Bitrate}, {"Quality", progress.Quality}} {
		if metric.value != "" && metric.value != "N/A" {
			metrics = append(metrics, a.T(metric.key)+": "+metric.value)
		}
	}
	ui.Text(c, strings.Join(metrics, " · ")).FontSize(12).Selectable()
}
