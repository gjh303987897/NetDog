//go:build linux && !android

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFileManagerInheritsUnconfiguredLocalShellDirectory(t *testing.T) {
	shim := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\nunset ENV\nexec /bin/sh -i\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shim)
	a := New()
	t.Cleanup(a.CloseAll)
	a.OpenLocalTerminal()
	id, terminal := a.Active, a.terminals[a.Active]
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	changeDirectory := func(dir, marker string) {
		t.Helper()
		terminal.Send([]byte("cd '" + strings.ReplaceAll(dir, "'", "'\\''") + "' && printf '%%s%s\\n' " + marker + "\r"))
		waitSSHState(t, a, func() bool { return strings.Contains(terminal.Text(), "%s"+marker) })
	}
	first, second := t.TempDir(), t.TempDir()
	changeDirectory(first, "first")
	if dir := terminal.Dir(); dir != "" {
		t.Fatalf("test shell unexpectedly reported a directory: %q", dir)
	}
	a.update(func() { a.openFileManager(id) })
	pane := waitManager(t, a, id)
	changeDirectory(second, "second")
	if state := pane.session.Snapshot(); state.Path != first {
		t.Fatalf("opening the manager should capture the shell's directory once: %q", state.Path)
	}
	a.update(func() {
		a.dismissFileManager(id)
		a.openFileManager(id)
	})
	if state := waitManager(t, a, id).session.Snapshot(); state.Path != second {
		t.Fatalf("reopening the manager should use the shell's new directory: %q", state.Path)
	}
}
