// Package mobileterm connects a Go VT screen to an SSH PTY for the mobile UI.
package mobileterm

import (
	"bytes"
	"errors"
	"image/color"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"

	"netdog/internal/terminaloutput"
)

type Connection interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
}

type Session struct {
	conn                 Connection
	mu                   sync.Mutex
	vt                   *vt.Emulator
	defaultFG, defaultBG color.RGBA
	input                *io.PipeWriter
	stop                 sync.Once
	done                 chan struct{}
	outbound             chan []byte
	resized              chan struct{}
	output               bytes.Buffer
	rowIndex             outputRowIndex
	outputVersion        atomic.Uint64
}

func New(conn Connection, history int, changed func(), ended func(error)) *Session {
	screen := vt.NewEmulator(80, 24)
	screen.SetScrollbackSize(max(1, min(history, 2500)))
	s := &Session{
		conn: conn, vt: screen, input: screen.InputPipe().(*io.PipeWriter),
		defaultFG: color.RGBA{255, 255, 255, 255}, defaultBG: color.RGBA{0, 0, 0, 255},
		done: make(chan struct{}), outbound: make(chan []byte, 64), resized: make(chan struct{}, 1),
	}
	// Keep default colors identifiable after OSC 110/111 resets, which store
	// the current default color back into the emulator.
	screen.SetDefaultForegroundColor(&s.defaultFG)
	screen.SetDefaultBackgroundColor(&s.defaultBG)
	var endOnce sync.Once
	finish := func(err error) {
		endOnce.Do(func() {
			s.Close()
			if ended != nil {
				ended(err)
			}
		})
	}
	// The emulator synchronously writes device replies and encoded keystrokes
	// to its pipe. Drain it independently so a slow SSH socket never blocks
	// the IME, renderer, or VT parser. Bound the network backlog.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := screen.Read(buf)
			if err != nil {
				return
			}
			select {
			case <-s.done:
				return
			case s.outbound <- append([]byte(nil), buf[:n]...):
			default:
				finish(errors.New("terminal input queue is full"))
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case <-s.done:
				return
			case p := <-s.outbound:
				if _, err := conn.Write(p); err != nil {
					finish(err)
					return
				}
			case <-s.resized:
				s.mu.Lock()
				cols, rows := s.vt.Width(), s.vt.Height()
				s.mu.Unlock()
				if err := conn.Resize(cols, rows); err != nil {
					finish(err)
					return
				}
			}
		}
	}()
	go func() {
		buf := make([]byte, 16*1024)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				s.write(buf[:n])
				if changed != nil {
					changed()
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				finish(err)
				return
			}
		}
	}()
	return s
}

func (s *Session) write(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	wasAlt := s.vt.IsAltScreen()
	_, _ = s.vt.Write(p)
	s.indexOutputRows()
	s.outputVersion.Add(1)
	if !wasAlt && !s.vt.IsAltScreen() {
		s.output.Next(max(0, s.output.Len()+len(p)-terminaloutput.MaxSnapshot))
		s.output.Write(p)
	}
}

// History supplies the bounded PTY output used by native command summaries.
func (s *Session) History() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt.IsAltScreen() {
		return nil
	}
	return bytes.Clone(s.output.Bytes())
}

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Close() {
	s.stop.Do(func() {
		close(s.done)
		// Close the pipe to wake VT.Read without mutating the emulator while
		// the reader is blocked in it.
		_ = s.input.Close()
		go s.conn.Close()
	})
}

func (s *Session) Resize(cols, rows int) {
	cols, rows = min(240, max(2, cols)), min(120, max(2, rows))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vt.Width() == cols && s.vt.Height() == rows {
		return
	}
	s.vt.Resize(cols, rows)
	s.rowIndex = outputRowIndex{active: s.rowIndex.active, generation: s.rowIndex.generation + 1}
	s.indexOutputRows()
	s.outputVersion.Add(1)
	select {
	case s.resized <- struct{}{}:
	default:
	}
}

const (
	Enter     = uv.KeyEnter
	Escape    = uv.KeyEscape
	Tab       = uv.KeyTab
	Backspace = uv.KeyBackspace
	Delete    = uv.KeyDelete
	Home      = uv.KeyHome
	End       = uv.KeyEnd
	PageUp    = uv.KeyPgUp
	PageDown  = uv.KeyPgDown
	Up        = uv.KeyUp
	Down      = uv.KeyDown
	Left      = uv.KeyLeft
	Right     = uv.KeyRight
	Ctrl      = uv.ModCtrl
	Alt       = uv.ModAlt
	Shift     = uv.ModShift
)

type Modifiers = uv.KeyMod

func (s *Session) Key(code rune, mods Modifiers) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vt.SendKey(uv.KeyPressEvent{Code: code, Mod: mods})
}

// TypeText sends committed keyboard input without the bracketed paste markers.
func (s *Session) TypeText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vt.SendText(text)
}

func (s *Session) Text(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Newlines from a pasted multi-line value use the remote TTY's Enter.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	s.vt.Paste(strings.ReplaceAll(text, "\n", "\r"))
}

type Run struct {
	Col, Width              int
	Text                    string
	FG, BG                  color.Color
	Bold, Italic, Underline bool
}

type Frame struct {
	Lines                [][]Run
	RowIDs               []any
	CursorX, CursorY     int
	CursorVisible        bool
	History, Offset      int
	FG, BG               color.Color
	DefaultBG, Alternate bool
}

func (s *Session) Frame(offset int) Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame(offset)
}

// FrameWithColors follows the app appearance while preserving program colors.
func (s *Session) FrameWithColors(offset int, fg, bg color.RGBA) Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaultFG, s.defaultBG = fg, bg
	return s.frame(offset)
}

func (s *Session) frame(offset int) Frame {
	term := s.vt
	fg, bg := term.ForegroundColor(), term.BackgroundColor()
	frame := Frame{
		Lines: make([][]Run, term.Height()), FG: fg, BG: bg,
		DefaultBG: bg == &s.defaultBG, Alternate: term.IsAltScreen(),
	}
	// Frames are drawn after releasing the lock. Keep copies of the defaults.
	if fg == &s.defaultFG {
		frame.FG = s.defaultFG
	}
	if frame.DefaultBG {
		frame.BG = s.defaultBG
	}
	if !frame.Alternate {
		frame.History = term.ScrollbackLen()
	}
	frame.Offset = min(frame.History, max(0, offset))
	cursor := term.CursorPosition()
	frame.CursorX, frame.CursorY = cursor.X, cursor.Y
	frame.CursorVisible = frame.Offset == 0 && !term.CursorHidden()
	if s.rowIndex.active && !frame.Alternate {
		frame.RowIDs = make([]any, len(frame.Lines))
		for y := range frame.RowIDs {
			frame.RowIDs[y] = s.terminalRowID(frame.History + y - frame.Offset)
		}
	}
	for y := range frame.Lines {
		var runs []Run
		row := y - frame.Offset
		for x := 0; x < term.Width(); x++ {
			var cell *uv.Cell
			if row < 0 {
				cell = term.ScrollbackCellAt(x, frame.History+row)
			} else {
				cell = term.CellAt(x, row)
			}
			if cell == nil || cell.Width == 0 {
				continue
			}
			fg, bg := cell.Style.Fg, cell.Style.Bg
			if cell.Style.Attrs&uv.AttrReverse != 0 {
				fg, bg = bg, fg
				if fg == nil {
					fg = frame.BG
				}
				if bg == nil {
					bg = frame.FG
				}
			}
			text := cell.Content
			if cell.Style.Attrs&uv.AttrConceal != 0 {
				text = " "
			}
			if bg == nil && (text == "" || text == " ") {
				continue
			}
			runs = append(runs, Run{Col: x, Width: cell.Width, Text: text, FG: fg, BG: bg,
				Bold: cell.Style.Attrs&uv.AttrBold != 0, Italic: cell.Style.Attrs&uv.AttrItalic != 0,
				Underline: cell.Style.Underline != 0})
		}
		frame.Lines[y] = runs
	}
	return frame
}
