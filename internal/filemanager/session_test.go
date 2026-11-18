package filemanager

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func awaitState(t *testing.T, s *Session, ready func(State) bool) State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state := s.Snapshot()
		if ready(state) {
			return state
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("file manager did not settle: %+v", s.Snapshot())
	return State{}
}
func send(t *testing.T, s *Session, keys string) {
	t.Helper()
	if _, err := s.Write([]byte(keys)); err != nil {
		t.Fatal(err)
	}
}
func localSession(t *testing.T, directory string) *Session {
	t.Helper()
	s := New(Options{
		Directory: directory, Title: "Test",
		Connect: func(context.Context) (*FS, error) { return Local(), nil },
	})
	t.Cleanup(func() { _ = s.Close(); <-s.Done() })
	awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == directory })
	return s
}
func gotoDirectory(t *testing.T, s *Session, directory string) {
	t.Helper()
	send(t, s, ":\x15"+directory+"\r")
	awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == directory && state.Prompt == "" })
}
func filterName(t *testing.T, s *Session, name string) {
	t.Helper()
	send(t, s, "/\x15"+name+"\r")
	awaitState(t, s, func(state State) bool { return state.Filter == name && state.Prompt == "" })
}

func TestKeyboardFileOperationsAndDeleteConfirmation(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "destination"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(root, "notes.txt"), "contents")
	s := localSession(t, root)
	filterName(t, s, "notes")
	send(t, s, "y")
	awaitState(t, s, func(state State) bool { return state.Clipboard == 1 })
	gotoDirectory(t, s, filepath.Join(root, "destination"))
	send(t, s, "p")
	awaitState(t, s, func(state State) bool { return !state.Busy && len(state.Entries) == 1 })
	send(t, s, "r\x15renamed.txt\r")
	awaitState(t, s, func(state State) bool {
		return !state.Busy && len(state.Entries) == 1 && state.Entries[0].Name == "renamed.txt"
	})
	send(t, s, "Dno\r")
	awaitState(t, s, func(state State) bool { return state.Notice == "Canceled" })
	if _, err := os.Stat(filepath.Join(root, "destination", "renamed.txt")); err != nil {
		t.Fatal("unconfirmed deletion changed the file")
	}
	send(t, s, "Dyes\r")
	awaitState(t, s, func(state State) bool { return !state.Busy && len(state.Entries) == 0 })
	send(t, s, "a中文目录\r")
	awaitState(t, s, func(state State) bool {
		return !state.Busy && len(state.Entries) == 1 && state.Entries[0].Name == "中文目录"
	})
}

func TestKeysSelectionUTF8PasteAndTerminalEscapeSanitizing(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "a.txt"), "one")
	writeFixture(t, filepath.Join(root, "b.txt"), "two")
	writeFixture(t, filepath.Join(root, ".hidden"), "secret")
	s := localSession(t, root)
	send(t, s, " ")
	awaitState(t, s, func(state State) bool {
		return len(state.Selected) == 1 && state.Selected[filepath.Join(root, "a.txt")] && state.Cursor == 0
	})
	send(t, s, " ")
	awaitState(t, s, func(state State) bool { return len(state.Selected) == 0 && state.Cursor == 0 })
	send(t, s, " ")
	awaitState(t, s, func(state State) bool { return len(state.Selected) == 1 && state.Cursor == 0 })
	send(t, s, "v")
	awaitState(t, s, func(state State) bool {
		return len(state.Selected) == 1 && state.Selected[filepath.Join(root, "b.txt")]
	})
	send(t, s, "u.")
	awaitState(t, s, func(state State) bool { return state.Hidden && len(state.Entries) == 3 && len(state.Selected) == 0 })
	send(t, s, "j")
	awaitState(t, s, func(state State) bool { return state.Cursor == 1 })
	send(t, s, "\x1b")
	send(t, s, "[A")
	awaitState(t, s, func(state State) bool { return state.Cursor == 0 })
	send(t, s, "a\x1b[200~中文qDyes\r\x1b[201~")
	awaitState(t, s, func(state State) bool { return state.Input == "中文qDyes" && state.Prompt == "mkdir" })
	send(t, s, "\x1b")
	awaitState(t, s, func(state State) bool { return state.Prompt == "" })
	if got := safeText("\x1b]52;c;bad\a\u202e.txt"); strings.ContainsAny(got, "\x1b\a\u202e") {
		t.Fatal("terminal escape or bidi control was not sanitized:", got)
	}
	if got := fit("中文abcdef", 5); got != "中文a" {
		t.Fatalf("wide filename layout=%q", got)
	}
}

func TestQuitCancelsConnectionAndWakesReaders(t *testing.T) {
	connected := make(chan struct{})
	exit := make(chan struct{})
	s := New(Options{
		Connect: func(ctx context.Context) (*FS, error) {
			close(connected)
			<-ctx.Done()
			return nil, ctx.Err()
		},
		OnExit: func() { close(exit) },
	})
	<-connected
	send(t, s, "q")
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("quit waited for filesystem I/O")
	}
	select {
	case <-exit:
	default:
		t.Fatal("exit callback was not invoked")
	}
	if _, err := s.Write([]byte("j")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write after close: %v", err)
	}
}

func TestFrameFitsTerminalAndCannotEmitPreviewCommands(t *testing.T) {
	s := &Session{options: Options{}}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {40, 8}, {12, 5}} {
		m := &model{
			State: State{
				Path: "/tmp", Preview: "hello\x1b]9;netcatty-markdown\a\n中文",
				Selected: map[string]bool{},
			},
			cols: size[0], rows: size[1],
		}
		frame := s.render(m)
		if strings.Contains(frame, "]9;netcatty-markdown\a") {
			t.Fatal("preview escaped into host notifications")
		}
		if lines := strings.Count(frame, "\r\n") + 1; lines != size[1] {
			t.Fatalf("%v: rendered %d lines", size, lines)
		}
	}
}

func TestNativeFileListActions(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(child, "note.md")
	writeFixture(t, note, "# Touch preview")
	s := New(Options{
		Directory: root, NativePreview: true, NativeList: true, PreviewDisabled: true,
		Connect: func(context.Context) (*FS, error) { return Local(), nil },
	})
	t.Cleanup(func() { _ = s.Close(); <-s.Done() })
	awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == root })
	s.Act(OpenEntry, child)
	awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == child })
	s.Act(SelectEntry, note)
	s.SetPreviewEnabled(true)
	awaitState(t, s, func(state State) bool {
		return state.PreviewContent != nil && state.PreviewContent.Kind == PreviewMarkdown && state.PreviewContent.Path == note
	})
	s.SetPreviewEnabled(false)
	s.Act(ParentDirectory, "")
	awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == root && state.PreviewContent == nil })
}
