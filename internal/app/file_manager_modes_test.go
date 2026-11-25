package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
	"netdog/internal/theme"
)

func TestFileManagerModesPreserveDirectoryAndSelection(t *testing.T) {
	for _, platform := range []string{"linux", "windows", "darwin", "android", "ios", "ipad"} {
		t.Run(platform, func(t *testing.T) {
			dir := t.TempDir()
			folder := filepath.Join(dir, "documents")
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(folder, "readme.md")
			if err := os.WriteFile(path, []byte("# Notes"), 0o600); err != nil {
				t.Fatal(err)
			}

			mobile := platform == "android" || platform == "ios" || platform == "ipad"
			var a *App
			if mobile {
				a = New()
				osName := platform
				if platform == "ipad" {
					osName = "ios"
				}
				a.MobileWindowOptions(osName)
				t.Cleanup(a.CloseAll)
				a.Active = "files"
				a.fileManagers[a.Active] = &fileManagerPane{
					session: filemanager.New(filemanager.Options{
						Directory: dir, NativePreview: true, Graphical: true, PreviewDisabled: true,
						Connect: func(context.Context) (*filemanager.FS, error) { return filemanager.Local(), nil },
					}),
				}
			} else {
				a, _ = testFileManagerApp(t, dir)
				a.WindowOptions(platform)
				a.openFileManager(a.Active)
			}
			a.Settings.Language = domain.LanguageEnglish
			a.ApplyLanguage()
			id := a.Active
			pane := waitManager(t, a, id)
			width := 375
			if !mobile || platform == "ipad" {
				width = 1024
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Children(func() {
					a.fileManagerModeSetting(c)
					if mobile {
						a.mobileFilesView(c, id)
					} else {
						a.fileManagerView(c, id, theme.Palette{})
					}
				})
			}, width, 720)
			click := func(label string) {
				t.Helper()
				tt.Frame()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			wait := func(ready func(filemanager.State) bool) {
				t.Helper()
				deadline := time.Now().Add(3 * time.Second)
				for {
					if state := pane.session.Snapshot(); !state.Busy && ready(state) {
						tt.Frame()
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("file manager did not update: %+v", pane.session.Snapshot())
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			if !mobile {
				click("Terminal mode")
				click("Graphical mode")
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, "Open"); ok {
				t.Fatal("graphical mode still shows an Open button")
			}
			actions, actionsOK := tt.Find("File actions")
			preview, previewOK := tt.Find("Show preview")
			if !actionsOK || !previewOK || actions.X+actions.W > preview.X || actions.Y != preview.Y {
				t.Fatalf("file actions and preview are not on the same toolbar: %+v and %+v", actions, preview)
			}
			click("documents")
			if !mobile {
				tt.Key(0, ui.KeyEnter)
			}
			wait(func(s filemanager.State) bool { return s.Path == folder })
			click("Select readme.md")
			wait(func(s filemanager.State) bool { return s.Selected[path] })
			click("Graphical mode")
			click("Terminal mode")
			if a.fileManagers[id] != pane || !pane.session.Snapshot().Selected[path] {
				t.Fatal("switching to the terminal replaced or reset the file manager")
			}
			if mobile {
				deadline := time.Now().Add(3 * time.Second)
				for {
					var screen strings.Builder
					for _, line := range pane.mobileTerm.Frame(0).Lines {
						for _, run := range line {
							screen.WriteString(run.Text)
						}
					}
					if strings.Contains(screen.String(), "readme.md") {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("mobile terminal did not render the current directory contents")
					}
					time.Sleep(5 * time.Millisecond)
				}
				click("Toggle selection")
				wait(func(s filemanager.State) bool { return !s.Selected[path] })
				click("Toggle selection")
				wait(func(s filemanager.State) bool { return s.Selected[path] })
			}
			click("Terminal mode")
			click("Graphical mode")
			state := pane.session.Snapshot()
			if state.Path != folder || !state.Selected[path] || !tt.HasText("readme.md") {
				t.Fatal("switching back did not restore the directory and selected file")
			}
		})
	}
}
