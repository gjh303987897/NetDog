package filemanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"netdog/internal/domain"
)

type Options struct {
	Connect   func(context.Context) (*FS, error)
	Directory string
	Title     string
	CacheDir  string
	Translate func(string, ...any) string
	Open      func(string) error
	Upload    func(context.Context, *FS, string) error
	Download  func(context.Context, *FS, []string) error
	OnExit    func()
	OnChange  func()
	// OnNotice lets the host display transient notices outside the file list.
	OnNotice func(string, ...any)
	// ConnectPreview opens a separate filesystem connection for remote preview reads.
	ConnectPreview func(context.Context) (*FS, error)
	// NativePreview leaves the right-hand column to the host's native renderer.
	NativePreview bool
	// Graphical starts a switchable session with its terminal renderer paused.
	Graphical bool
	// PreviewDisabled skips preview reads while preserving file operations.
	PreviewDisabled bool
}

// State is an immutable snapshot; no UI or terminal objects enter this model.
type State struct {
	Path, Title, Filter, Notice, Prompt, Input string
	Entries, Parent                            []domain.FileEntry
	Preview                                    string
	PreviewContent                             *Preview
	Cursor                                     int
	Selected                                   map[string]bool
	Hidden, Busy                               bool
	Navigating                                 bool
	PreviewDisabled                            bool
	LogPreviewHead                             bool
	Sort                                       domain.FileSort
	Clipboard                                  int
}

type model struct {
	State
	fs                  *FS
	all                 []domain.FileEntry
	clipboard           []string
	cut                 bool
	cols, rows, offset  int
	previewSequence     uint64
	previewCancel       context.CancelFunc
	previewEntry        domain.FileEntry
	previewHidden       bool
	previewSort         domain.FileSort
	pending, inputBytes string
	pasting             bool
	previousFilter      string
	help                bool
	noticeKey           string
	noticeArgs          []any
	nextNavigation      *fileAction
}

type result struct {
	apply func(*model)
	err   error
}
type pdfPageRequest struct {
	source *Preview
	page   int
}

type previewRequest struct {
	ctx      context.Context
	fs       *FS
	path     string
	sequence uint64
	hidden   bool
	order    domain.FileSort
	logHead  bool
	pdfPage  pdfPageRequest
	progress *PreviewProgress
}
type previewResult struct {
	content  *Preview
	sequence uint64
}

// Session is a virtual terminal connection. A single loop owns interaction
// state; filesystem jobs run outside it, and screen updates are coalesced.
type Session struct {
	options         Options
	ctx             context.Context
	cancel          context.CancelFunc
	input           chan []byte
	actions         chan fileAction
	sizes           chan [2]int
	refresh         chan struct{}
	redraw          chan struct{}
	results         chan result
	preview         chan previewRequest
	previews        chan previewResult
	pdfPages        chan pdfPageRequest
	frames          chan []byte
	done            chan struct{}
	state           atomic.Pointer[State]
	previewDisabled atomic.Bool
	terminalPaused  atomic.Bool
	logPreviewHead  atomic.Bool
	readMu          sync.Mutex
	unread          []byte
}

func New(options Options) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		options: options, ctx: ctx, cancel: cancel,
		input: make(chan []byte, 64), actions: make(chan fileAction, 8), sizes: make(chan [2]int, 1),
		refresh: make(chan struct{}, 1), redraw: make(chan struct{}, 1),
		results: make(chan result, 8), preview: make(chan previewRequest, 1),
		previews: make(chan previewResult, 1), pdfPages: make(chan pdfPageRequest, 1), frames: make(chan []byte, 1),
		done: make(chan struct{}),
	}
	s.previewDisabled.Store(options.PreviewDisabled)
	s.terminalPaused.Store(options.Graphical)
	go s.previewLoop()
	go s.loop()
	return s
}

func (s *Session) text(source string, args ...any) string {
	if s.options.Translate != nil {
		return s.options.Translate(source, args...)
	}
	return fmt.Sprintf(source, args...)
}

func (s *Session) label(source string) string {
	if s.options.Translate != nil {
		return s.options.Translate(source)
	}
	return source
}

func (s *Session) notice(m *model, key string, args ...any) {
	m.noticeKey, m.noticeArgs = key, args
	m.Notice = s.text(key, args...)
	if s.options.OnNotice != nil && !m.Busy && key != "Ready" {
		s.options.OnNotice(key, args...)
	}
}

// Refresh redraws translated labels and the current preview.
func (s *Session) Refresh() {
	select {
	case s.refresh <- struct{}{}:
	default:
	}
}

// SetTerminalVisible redraws the terminal when its view returns.
func (s *Session) SetTerminalVisible(visible bool) {
	if s.terminalPaused.Swap(!visible) != !visible {
		select {
		case s.redraw <- struct{}{}:
		default:
		}
	}
}

// ShowPDFPage requests a zero-based page using the bytes already loaded for
// source. The session ignores requests from a superseded preview.
func (s *Session) ShowPDFPage(source *Preview, page int) {
	select {
	case <-s.pdfPages:
	default:
	}
	select {
	case s.pdfPages <- pdfPageRequest{source: source, page: page}:
	default:
	}
}

// SetPreviewEnabled updates the current session without reconnecting or
// changing its directory, cursor, selection or clipboard.
func (s *Session) SetPreviewEnabled(enabled bool) {
	disabled := !enabled
	if s.previewDisabled.Swap(disabled) != disabled {
		s.Refresh()
	}
}

// SetLogPreviewTail switches between a bounded prefix and suffix of logs.
func (s *Session) SetLogPreviewTail(tail bool) {
	head := !tail
	if s.logPreviewHead.Swap(head) != head {
		s.Refresh()
	}
}

func (s *Session) Snapshot() State {
	state := s.state.Load()
	if state == nil {
		return State{Busy: true}
	}
	copy := *state
	copy.Entries = slices.Clone(state.Entries)
	copy.Parent = slices.Clone(state.Parent)
	copy.Selected = make(map[string]bool, len(state.Selected))
	for name, selected := range state.Selected {
		copy.Selected[name] = selected
	}
	return copy
}

// CurrentEntry reads the cursor target from the immutable published state.
func (s *Session) CurrentEntry() (domain.FileEntry, bool) {
	state := s.state.Load()
	if state == nil || state.Busy || state.Cursor < 0 || state.Cursor >= len(state.Entries) {
		return domain.FileEntry{}, false
	}
	return state.Entries[state.Cursor], true
}

// CurrentPreview returns immutable content without copying directory listings
// or selection maps on every UI frame.
func (s *Session) CurrentPreview() *Preview {
	if state := s.state.Load(); state != nil {
		return state.PreviewContent
	}
	return nil
}

func (s *Session) Done() <-chan struct{} { return s.done }
func (s *Session) Close() error {
	s.cancel()
	return nil
}
func (s *Session) Read(p []byte) (int, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	if len(s.unread) == 0 {
		select {
		case s.unread = <-s.frames:
			if s.unread == nil {
				return 0, io.EOF
			}
		case <-s.ctx.Done():
			return 0, io.EOF
		}
	}
	n := copy(p, s.unread)
	s.unread = s.unread[n:]
	return n, nil
}
func (s *Session) Write(p []byte) (int, error) {
	// Terminal paste is bounded, too. Never let a clipboard allocate unbounded
	// input or block the UI while a remote directory is loading.
	if len(p) > 64<<10 {
		return 0, fmt.Errorf("file manager input is too large")
	}
	select {
	case <-s.ctx.Done():
		return 0, io.ErrClosedPipe
	default:
	}
	select {
	case s.input <- slices.Clone(p):
		return len(p), nil
	case <-s.ctx.Done():
		return 0, io.ErrClosedPipe
	default:
		return 0, fmt.Errorf("file manager input queue is full")
	}
}
func (s *Session) Resize(cols, rows int) error {
	size := [2]int{max(1, min(cols, 500)), max(1, min(rows, 200))}
	select {
	case <-s.sizes:
	default:
	}
	select {
	case s.sizes <- size:
	default:
	}
	return nil
}

func (s *Session) loop() {
	m := &model{State: State{
		Title: s.options.Title, Selected: map[string]bool{},
		PreviewDisabled: s.previewDisabled.Load(),
	}, cols: 80, rows: 24}
	defer close(s.done)
	defer close(s.frames)
	defer func() {
		if m.fs != nil {
			_ = m.fs.Close()
		}
		if s.options.OnExit != nil {
			s.options.OnExit()
		}
	}()
	s.job(m, func(ctx context.Context) (func(*model), error) {
		fs, err := s.options.Connect(ctx)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			_ = fs.Close()
			return nil, ctx.Err()
		}
		// Every operation shares a dedicated, cancellable file connection.
		context.AfterFunc(ctx, func() { _ = fs.Close() })
		home, err := fs.Home()
		if err != nil {
			_ = fs.Close()
			return nil, err
		}
		dir := s.options.Directory
		if dir == "" {
			dir = home
		}
		dir, err = fs.Resolve(home, dir)
		if err != nil {
			_ = fs.Close()
			return nil, err
		}
		entries, err := fs.List(dir)
		fallback := false
		if err != nil && dir != home {
			dir, entries, err, fallback = home, nil, nil, true
			entries, err = fs.List(home)
		}
		if err != nil {
			_ = fs.Close()
			return nil, err
		}
		parent, _ := fs.List(fs.Parent(dir))
		return func(m *model) {
			m.fs, m.Path, m.all, m.Parent = fs, dir, entries, parent
			if fallback {
				s.notice(m, "The terminal directory is unavailable; showing the home directory.")
			}
			s.filter(m, "")
		}, nil
	})
	s.publish(m)
	escapeTimer := time.NewTimer(time.Hour)
	escapeTimer.Stop()
	defer escapeTimer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case size := <-s.sizes:
			m.cols, m.rows = size[0], size[1]
		case <-s.redraw:
		case <-s.refresh:
			m.PreviewDisabled = s.previewDisabled.Load()
			m.LogPreviewHead = s.logPreviewHead.Load()
			m.Notice = s.text(m.noticeKey, m.noticeArgs...)
			m.previewEntry = domain.FileEntry{}
			s.requestPreview(m)
		case requested := <-s.pdfPages:
			p := requested.source
			if !s.previewDisabled.Load() && p != nil && p == m.PreviewContent && p.Kind == PreviewPDF && p.PDF != nil &&
				requested.page >= 0 && requested.page < max(1, p.PDFPageCount) {
				s.queuePreview(m, previewRequest{fs: m.fs, path: p.Path, pdfPage: requested}, p.Name)
			}
		case action := <-s.actions:
			s.handleFileAction(m, action)
		case bytes := <-s.input:
			s.keys(m, string(bytes))
			if m.inputBytes == "\x1b" {
				escapeTimer.Reset(30 * time.Millisecond)
			}
		case <-escapeTimer.C:
			if m.inputBytes == "\x1b" {
				m.inputBytes = ""
				s.key(m, "escape")
			}
		case r := <-s.results:
			// A click and the filesystem result can become ready together.
			// Resolve queued navigation against the directory still on screen.
			if m.Navigating {
				for range len(s.actions) {
					s.handleFileAction(m, <-s.actions)
				}
			}
			m.Busy = false
			m.Navigating = false
			if next := m.nextNavigation; next != nil {
				m.nextNavigation = nil
				s.handleFileAction(m, *next)
				break
			}
			if r.err != nil {
				s.notice(m, "File operation failed: %s", r.err)
			} else {
				s.notice(m, "Ready")
				if r.apply != nil {
					r.apply(m)
				}
			}
			s.requestPreview(m)
		case r := <-s.previews:
			if r.sequence == m.previewSequence && !s.previewDisabled.Load() {
				m.previewCancel()
				m.previewCancel = nil
				m.PreviewContent, m.Preview = r.content, r.content.Text
				if r.content.Message != "" {
					m.Preview = s.label(r.content.Message)
				}
			}
		}
		s.publish(m)
	}
}

func (s *Session) job(m *model, f func(context.Context) (func(*model), error)) {
	m.Busy = true
	if s.terminalPaused.Load() {
		s.notice(m, "Working…")
	} else {
		s.notice(m, "Working… Press q to close and cancel.")
	}
	go func() {
		apply, err := f(s.ctx)
		select {
		case s.results <- result{apply, err}:
		case <-s.ctx.Done():
		}
	}()
}

func (s *Session) publish(m *model) {
	state := m.State
	state.Entries, state.Parent = slices.Clone(m.Entries), slices.Clone(m.Parent)
	state.Selected = make(map[string]bool, len(m.Selected))
	for p, selected := range m.Selected {
		state.Selected[p] = selected
	}
	state.Clipboard = len(m.clipboard)
	s.state.Store(&state)
	if s.options.OnChange != nil {
		s.options.OnChange()
	}
	if s.terminalPaused.Load() {
		return
	}
	frame := []byte(s.render(m))
	select {
	case <-s.frames:
	default:
	}
	select {
	case s.frames <- frame:
	default:
	}
}

func (s *Session) current(m *model) (domain.FileEntry, bool) {
	if m.Cursor < 0 || m.Cursor >= len(m.Entries) {
		return domain.FileEntry{}, false
	}
	return m.Entries[m.Cursor], true
}
func (s *Session) filter(m *model, selected string) {
	m.Entries = domain.FileEntries(m.all, m.Filter, m.Hidden, m.Sort)
	m.Cursor = min(max(0, m.Cursor), max(0, len(m.Entries)-1))
	for i, e := range m.Entries {
		if e.Path == selected {
			m.Cursor = i
			break
		}
	}
	s.requestPreview(m)
}
func (s *Session) selected(m *model) []string {
	out := []string{}
	for _, entry := range m.all {
		if m.Selected[entry.Path] {
			out = append(out, entry.Path)
		}
	}
	if len(out) == 0 {
		if e, ok := s.current(m); ok {
			out = append(out, e.Path)
		}
	}
	return out
}
func (s *Session) navigate(m *model, directory, selected string) {
	fs, base := m.fs, m.Path
	m.Navigating = true
	s.job(m, func(ctx context.Context) (func(*model), error) {
		dir, err := fs.Resolve(base, directory)
		if err != nil {
			return nil, err
		}
		entries, err := fs.List(dir)
		if err != nil {
			return nil, err
		}
		parent, _ := fs.List(fs.Parent(dir))
		return func(m *model) {
			m.Path, m.all, m.Parent = dir, entries, parent
			m.Filter, m.Cursor, m.offset = "", 0, 0
			m.Selected = map[string]bool{}
			m.previewEntry = domain.FileEntry{}
			s.filter(m, selected)
		}, nil
	})
}
func (s *Session) reload(m *model) {
	current := ""
	if entry, ok := s.current(m); ok {
		current = entry.Path
	}
	s.navigate(m, m.Path, current)
}

func (s *Session) requestPreview(m *model) {
	entry, ok := s.current(m)
	if !m.PreviewDisabled && ok && m.PreviewContent != nil && entry == m.previewEntry &&
		m.Hidden == m.previewHidden && m.Sort == m.previewSort {
		return
	}
	if m.PreviewDisabled || !ok || m.fs == nil {
		s.cancelPreview(m)
		m.previewEntry = domain.FileEntry{}
		return
	}
	m.previewEntry, m.previewHidden, m.previewSort = entry, m.Hidden, m.Sort
	s.queuePreview(m, previewRequest{fs: m.fs, path: entry.Path, hidden: m.Hidden, order: m.Sort, logHead: m.LogPreviewHead}, entry.Name)
}

func (s *Session) cancelPreview(m *model) {
	if m.previewCancel != nil {
		m.previewCancel()
		m.previewCancel = nil
	}
	m.previewSequence++
	m.Preview, m.PreviewContent = "", nil
}

func (s *Session) queuePreview(m *model, request previewRequest, name string) {
	s.cancelPreview(m)
	request.ctx, m.previewCancel = context.WithCancel(s.ctx)
	request.sequence = m.previewSequence
	if s.options.ConnectPreview != nil && request.pdfPage.source == nil {
		request.progress = NewPreviewProgress(s.options.OnChange)
	}
	m.PreviewContent = &Preview{Kind: PreviewLoading, Path: request.path, Name: name, Progress: request.progress}
	select {
	case <-s.preview:
	default:
	}
	select {
	case s.preview <- request:
	default:
	}
}
func (s *Session) previewLoop() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case request := <-s.preview:
			// Coalesce fast cursor movement before starting filesystem reads.
			timer := time.NewTimer(60 * time.Millisecond)
			select {
			case <-request.ctx.Done():
				timer.Stop()
				continue
			case <-timer.C:
			}
			content, err := s.loadPreview(request)
			if request.ctx.Err() != nil {
				continue
			}
			if err != nil {
				message := "Could not load this preview. Refresh or open the file with the default application."
				if errors.Is(err, context.DeadlineExceeded) {
					message = "Preview timed out. Refresh or open the file with the default application."
				}
				content = &Preview{Kind: PreviewUnavailable, Path: request.path, Name: request.fs.Base(request.path),
					Message: message}
			}
			select {
			case s.previews <- previewResult{content, request.sequence}:
			case <-s.ctx.Done():
				return
			}
		}
	}
}

func (s *Session) loadPreview(request previewRequest) (*Preview, error) {
	if source := request.pdfPage.source; source != nil {
		return RenderPDFPreview(request.ctx, source, request.pdfPage.page)
	}
	if connect := s.options.ConnectPreview; connect != nil {
		return LoadRemotePreview(request.ctx, connect, request.path, request.hidden, request.order, request.logHead, request.progress)
	}
	ctx, cancel := context.WithTimeout(request.ctx, 15*time.Second)
	defer cancel()
	return request.fs.LoadPreview(ctx, request.path, request.hidden, request.order, request.logHead)
}

func (s *Session) open(m *model) {
	entry, ok := s.current(m)
	if !ok {
		return
	}
	fs := m.fs
	m.Navigating = entry.Mode.IsDir()
	s.job(m, func(ctx context.Context) (func(*model), error) {
		info, err := fs.Stat(entry.Path)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			entries, err := fs.List(entry.Path)
			if err != nil {
				return nil, err
			}
			parent, _ := fs.List(fs.Parent(entry.Path))
			return func(m *model) {
				m.Path, m.all, m.Parent = entry.Path, entries, parent
				m.Filter, m.Cursor, m.offset, m.Selected = "", 0, 0, map[string]bool{}
				s.filter(m, "")
			}, nil
		}
		if s.options.Open == nil {
			return nil, fmt.Errorf("desktop file opening is unavailable")
		}
		err = fs.OpenExternal(ctx, entry.Path, s.options.CacheDir, s.options.Open)
		return func(m *model) {
			if fs.IsRemote() {
				s.notice(m, "Opened a local copy. External changes are not uploaded.")
			} else {
				s.notice(m, "Opened with the default application.")
			}
		}, err
	})
}

func (s *Session) paste(m *model) {
	if len(m.clipboard) == 0 {
		return
	}
	fs, paths, directory, cut := m.fs, slices.Clone(m.clipboard), m.Path, m.cut
	s.job(m, func(ctx context.Context) (func(*model), error) {
		completed := map[string]bool{}
		var operationErr error
		for _, source := range paths {
			if operationErr = ctx.Err(); operationErr != nil {
				break
			}
			to := fs.Join(directory, fs.Base(source))
			if source == to {
				operationErr = fmt.Errorf("source and destination are the same")
				break
			}
			if cut {
				operationErr = fs.Rename(source, to)
			} else {
				operationErr = Copy(ctx, fs, source, fs, to)
			}
			if operationErr != nil {
				break
			}
			completed[source] = true
		}
		entries, listErr := fs.List(directory)
		return func(m *model) {
			m.all, m.Selected = entries, map[string]bool{}
			if cut {
				m.clipboard = slices.DeleteFunc(m.clipboard, func(p string) bool { return completed[p] })
			}
			s.filter(m, "")
			if err := errorsJoin(operationErr, listErr); err != nil {
				s.notice(m, "File operation failed: %s", err)
			}
		}, nil
	})
}

// Keep the original operation error even when a post-operation refresh fails.
func errorsJoin(operation, refresh error) error {
	if operation != nil {
		return operation
	}
	return refresh
}

func (s *Session) prompt(m *model, kind, value string) {
	m.Prompt, m.Input, m.pending = kind, value, ""
	if kind == "filter" {
		m.previousFilter = m.Filter
	}
}
func (s *Session) submit(m *model) {
	kind, input := m.Prompt, m.Input
	m.Prompt, m.Input = "", ""
	if kind == "filter" {
		return
	}
	if kind == "goto" {
		s.navigate(m, input, "")
		return
	}
	fs, directory := m.fs, m.Path
	paths := s.selected(m)
	entry, _ := s.current(m)
	if kind == "delete" && input != "yes" {
		s.notice(m, "Canceled")
		return
	}
	if kind != "delete" && !domain.ValidFileName(input) {
		s.notice(m, "Enter a valid file name without path separators.")
		return
	}
	s.job(m, func(ctx context.Context) (func(*model), error) {
		var operationErr error
		switch kind {
		case "mkdir":
			operationErr = fs.Mkdir(fs.Join(directory, input))
		case "rename":
			operationErr = fs.Rename(entry.Path, fs.Join(directory, input))
		case "delete":
			for _, path := range paths {
				if operationErr = fs.Remove(ctx, path); operationErr != nil {
					break
				}
			}
		}
		entries, listErr := fs.List(directory)
		return func(m *model) {
			m.all, m.Selected = entries, map[string]bool{}
			s.filter(m, fs.Join(directory, input))
			if err := errorsJoin(operationErr, listErr); err != nil {
				s.notice(m, "File operation failed: %s", err)
			}
		}, nil
	})
}

func (s *Session) transfer(m *model, upload bool) {
	fs, directory, paths := m.fs, m.Path, s.selected(m)
	if !fs.IsRemote() {
		s.notice(m, "Upload and download are available in SSH sessions.")
		return
	}
	s.job(m, func(ctx context.Context) (func(*model), error) {
		var err error
		if upload && s.options.Upload != nil {
			err = s.options.Upload(ctx, fs, directory)
		} else if !upload && s.options.Download != nil {
			err = s.options.Download(ctx, fs, paths)
		}
		entries, listErr := fs.List(directory)
		return func(m *model) {
			m.all = entries
			s.filter(m, "")
			if err := errorsJoin(err, listErr); err != nil {
				s.notice(m, "File operation failed: %s", err)
			}
		}, nil
	})
}

func promptSource(kind string) string {
	switch kind {
	case "filter":
		return "Filter"
	case "goto":
		return "Go to directory"
	case "mkdir":
		return "New directory"
	case "rename":
		return "Rename"
	case "delete":
		return "Delete permanently: type yes to confirm"
	}
	return kind
}

func (s State) PromptLabel() string { return promptSource(s.Prompt) }
