package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func TestFileManagerDockResizeFocusAndIndependentClose(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Notes"), 0o600); err != nil {
				t.Fatal(err)
			}
			a, conn := testFileManagerApp(t, dir)
			a.WindowOptions(platform)
			id, shell := a.Active, a.terminals[a.Active]
			a.openFileManager(id)
			pane := waitManager(t, a, id)
			tt := ui.NewTester(a.View, 1320, 820)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			list, ok := tt.Find("File manager")
			term, termOK := tt.Find("Terminal")
			if !ok || !termOK || term.X < list.X+list.W || !tt.Focused("File manager") {
				t.Fatal("file manager does not have its own pane beside the shell")
			}
			divider, ok := tt.Find("Divider")
			if !ok {
				t.Fatal("file-manager pane has no resize divider")
			}
			x, y := divider.X+divider.W/2, divider.Y+divider.H/2
			tt.Press(x, y)
			tt.Move(x+60, y)
			tt.Release(x+60, y)
			if pane.panelPercent <= 50 {
				t.Fatal("file-manager divider did not resize its pane")
			}
			if err := tt.Click("Terminal"); err != nil {
				t.Fatal(err)
			}
			tt.Type("shell")
			waitShortcutInput(t, conn, "shell")
			pressShortcut(tt, a.shortcuts()[domain.ShortcutFocusLeft])
			if !tt.Focused("File manager") || a.focusedFileManager != id {
				t.Fatal("directional focus did not reach the file-manager pane")
			}
			tt.Type(" ")
			deadline := time.Now().Add(3 * time.Second)
			for len(pane.session.Snapshot().Selected) != 1 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if len(pane.session.Snapshot().Selected) != 1 {
				t.Fatal("file-manager input was not isolated from its shell")
			}
			pressShortcut(tt, a.shortcuts()[domain.ShortcutFocusRight])
			if !tt.Focused("Terminal") || a.focusedFileManager != "" {
				t.Fatal("directional focus did not return to the original terminal")
			}
			tt.Type("-still-running")
			waitShortcutInput(t, conn, "shell-still-running")
			if err := tt.Click("Close file manager"); err != nil {
				t.Fatal(err)
			}
			if a.fileManagers[id] != nil || a.terminals[id] != shell || len(a.Sessions) != 1 ||
				!tt.Focused("Terminal") {
				t.Fatal("closing the independent file-manager pane affected its shell")
			}
			select {
			case <-pane.session.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("closed file-manager pane retained its file connection")
			}
		})
	}
}

func TestFileManagerDockCoexistsWithMonitorAndManagementPages(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	id, shell := a.Active, a.terminals[a.Active]
	a.openFileManager(id)
	pane := waitManager(t, a, id)
	a.monitorOpen = true
	a.monitorRun = &monitorRun{id: id, cancel: func() {}}
	a.monitorData[id] = monitorState{Snapshot: monitorFixture()}
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	metrics, metricsOK := tt.Find("System metrics")
	files, filesOK := tt.Find("File manager pane")
	term, termOK := tt.Find("Terminal")
	if !metricsOK || !filesOK || !termOK || files.X < metrics.X+metrics.W || term.X < files.X+files.W {
		t.Fatalf("monitor, file manager and terminal overlap: %+v / %+v / %+v", metrics, files, term)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("File manager pane"); ok {
		t.Fatal("the file-manager pane covers a management page")
	}
	a.SelectSession(id)
	tt.Frame()
	if _, ok := tt.Find("File manager pane"); !ok || a.fileManagers[id] != pane || a.terminals[id] != shell {
		t.Fatal("management navigation discarded the independent pane or its shell")
	}
	a.CloseSession(id)
	if a.fileManagers[id] != nil || a.focusedFileManager != "" || a.pendingFileFocus != "" {
		t.Fatal("closing the owner session retained a file-manager pane or focus request")
	}
}
