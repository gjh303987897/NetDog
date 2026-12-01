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
	screenRows      func() []terminaloutput.ScreenRow
	inline          inlineOutputRows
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

func (a *App) watchTerminalExtensions(id string, term outputTerminal, screen func() []terminaloutput.ScreenRow) {
	extra := a.extension(id)
	extra.source, extra.screenRows = term, screen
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
	stop, term, screen := make(chan struct{}), extra.source, extra.screenRows
	extra.stop = stop
	go func() {
		timer := time.NewTicker(100 * time.Millisecond)
		defer timer.Stop()
		last := baseline
		var seenVersion bool
		var lastVersion uint64
		versioned, hasVersion := term.(interface{ OutputVersion() uint64 })
		var lastRowID, previousLensRowID any
		var ffmpeg terminaloutput.FFmpegState
		var previousProgress terminaloutput.FFmpegState
		var previousLens, baselineLens string
		if lens := terminaloutput.InspectLens(string(baseline)); lens != nil {
			baselineLens = lens.Token
		}
		for {
			select {
			case <-stop:
				return
			case <-term.Done():
				a.update(func() {
					if a.terminalExtensions[id] == extra && extra.stop == stop {
						extra.FFmpeg, extra.FFmpegDismissed = nil, false
						extra.inline.progressID = nil
					}
				})
				return
			case <-timer.C:
			}
			if hasVersion {
				version := versioned.OutputVersion()
				if seenVersion && lastVersion == version {
					continue
				}
				seenVersion, lastVersion = true, version
			}
			var rows []terminaloutput.ScreenRow
			var offsets []int
			var history []byte
			if screen != nil {
				rows = screen()
				snapshot, positions := terminaloutput.ScreenHistory(rows)
				offsets, history = positions, []byte(snapshot)
			} else {
				history = terminaloutput.Tail(term.History(), terminaloutput.MaxSnapshot)
			}
			var rowID any
			if len(rows) > 0 {
				rowID = rows[len(rows)-1].ID
			}
			if bytes.Equal(history, last) && rowID == lastRowID {
				continue
			}
			last, lastRowID = bytes.Clone(history), rowID
			snapshot := string(history)
			lens := terminaloutput.InspectLens(snapshot)
			if snapshot == "" {
				ffmpeg = terminaloutput.FFmpegState{}
			} else {
				ffmpeg.Observe(snapshot)
			}
			var progress terminaloutput.FFmpegState
			if ffmpeg.Active() {
				if _, _, completed := terminaloutput.CompletedTerminalCommand(snapshot); !completed {
					progress = ffmpeg
				}
			}
			var lensToken string
			if lens != nil && lens.Token != baselineLens {
				lensToken = lens.Token
			}
			lensChanged := lensToken != previousLens || lensToken != "" && rowID != previousLensRowID
			if !lensChanged && progress == previousProgress {
				continue
			}
			previousProgress, previousLens, previousLensRowID = progress, lensToken, rowID
			var formatted []inlineDecoration
			if lensChanged && lensToken != "" {
				formatted = inlineRows(rows, snapshot, offsets, lens)
			}
			var progressID any
			var progressRow inlineOutputRow
			if progress.Active() {
				for i := len(rows) - 1; i >= 0; i-- {
					text := strings.TrimRight(rows[i].Text, " ")
					if strings.Contains(text, "time=") || strings.Contains(text, "out_time=") {
						percent := -1
						if progress.Duration > 0 {
							percent = int(100 * progress.Fraction())
						}
						progressID, progressRow = rows[i].ID, inlineOutputRow{raw: text, command: terminaloutput.FFmpegCommand, percent: percent}
						break
					}
				}
			}
			a.update(func() {
				if a.terminalExtensions[id] != extra || extra.stop != stop || a.Settings.TerminalOutputDisabled {
					return
				}
				extra.inline.add(formatted, progressID, progressRow)
				if extra.FFmpeg == nil || !progress.Active() {
					extra.FFmpegDismissed = false
				}
				extra.FFmpeg = nil
				if progress.Active() {
					extra.FFmpeg = &progress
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
		extra.FFmpeg, extra.FFmpegDismissed = nil, false
		extra.inline = inlineOutputRows{}
		if enabled && extra.source != nil {
			var baseline []byte
			if extra.screenRows != nil {
				snapshot, _ := terminaloutput.ScreenHistory(extra.screenRows())
				baseline = []byte(snapshot)
			} else {
				baseline = bytes.Clone(terminaloutput.Tail(extra.source.History(), terminaloutput.MaxSnapshot))
			}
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
	extra.rawOutput = !extra.rawOutput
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
	if len(extra.inline.rows) != 0 && m.Item(a.T("Show original terminal")).ID("show-original-output").Chosen() {
		a.SelectSession(id)
		a.toggleTerminalOutput(id)
	}
	if a.terminalOutputFFmpeg(extra) != nil {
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

func (a *App) terminalMarkdownPanel(c *ui.Context, id string, compact bool) {
	extra := a.terminalExtensions[id]
	if extra == nil || extra.rawOutput || !extra.MarkdownOpen || a.Settings.TerminalOutputDisabled {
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

func (a *App) terminalOutputFFmpeg(extra *terminalExtension) *terminaloutput.FFmpegState {
	if a.Settings.TerminalCommandOutputEnabled(terminaloutput.FFmpegCommand) {
		return extra.FFmpeg
	}
	return nil
}
