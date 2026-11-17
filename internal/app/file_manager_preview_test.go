package app

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
	"netcatty/internal/store"
)

func writeFilePreviewImage(t *testing.T, file string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 480, 300))
	for y := range 300 {
		for x := range 480 {
			pixel := color.RGBA{R: uint8(24 + x/4), G: uint8(58 + y/3), B: 190, A: 255}
			if x > 50 && x < 195 && y > 55 && y < 245 {
				pixel = color.RGBA{R: 74, G: 205, B: 182, A: 255}
			}
			if (x-330)*(x-330)+(y-150)*(y-150) < 75*75 {
				pixel = color.RGBA{R: 255, G: 194, B: 85, A: 255}
			}
			img.SetRGBA(x, y, pixel)
		}
	}
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(out, img); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func waitFilePreview(t *testing.T, tt *ui.Tester, pane *fileManagerPane, kind filemanager.PreviewKind) *filemanager.Preview {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if p := pane.session.CurrentPreview(); p != nil && p.Kind == kind {
			tt.Frame()
			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("file preview did not become %s: %+v", kind, pane.session.CurrentPreview())
	return nil
}

func TestFileManagerNativePreviewSelectionAndShellIsolation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"),
		[]byte("# Native preview\n\n**Formatted Markdown**\n\n- one\n- two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFilePreviewImage(t, filepath.Join(dir, "b.png"))
	a, conn := testFileManagerApp(t, dir)
	a.WindowOptions("linux")
	id, original := a.Active, a.terminals[a.Active]
	a.openFileManager(id)
	pane := waitManager(t, a, id)
	tt := ui.NewTester(a.View, 1180, 760)
	waitFilePreview(t, tt, pane, filemanager.PreviewMarkdown)
	if !tt.HasText("Native preview") || !tt.HasText("Formatted Markdown") || !tt.Focused("File manager") {
		t.Fatal("selection did not automatically show native Markdown or retained no keyboard focus")
	}
	left, ok := tt.Find("File manager")
	right, rightOK := tt.Find("File preview")
	if !ok || !rightOK || left.W < 100 || right.W < 100 ||
		right.X < left.X+left.W-1 || math.Abs(float64(left.W-right.W)) > 8 {
		t.Fatalf("file manager is not split into equal list and preview regions: %+v / %+v", left, right)
	}
	originalPreview := pane.session.CurrentPreview()
	for _, selected := range []bool{true, false} {
		tt.Type(" ")
		deadline := time.Now().Add(3 * time.Second)
		for pane.session.Snapshot().Selected[filepath.Join(dir, "a.md")] != selected && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		state := pane.session.Snapshot()
		if state.Selected[filepath.Join(dir, "a.md")] != selected || state.Cursor != 0 ||
			pane.session.CurrentPreview() != originalPreview {
			t.Fatal("Space moved the cursor, reloaded the preview or failed to toggle the current file")
		}
	}
	// Click the second file's row through the real native terminal widget.
	_, rows := pane.terminal.Size()
	tt.ClickAt(left.X+24, left.Y+left.H/float32(rows)*4.5)
	p := waitFilePreview(t, tt, pane, filemanager.PreviewImage)
	if p.Name != "b.png" || p.Width != 480 || p.Height != 300 {
		t.Fatalf("mouse selection did not update the image preview: %+v", p)
	}
	if _, ok := tt.Find("Image preview of b.png"); !ok {
		t.Fatal("image has no native accessible view")
	}
	bitmap := pane.previewBitmap
	tt.Frame()
	tt.Frame()
	if bitmap == nil || pane.previewBitmap != bitmap {
		t.Fatal("image bitmap is rebuilt on every frame")
	}
	tt.Key(0, ui.KeyUp)
	waitFilePreview(t, tt, pane, filemanager.PreviewMarkdown)
	if pane.previewBitmap != nil {
		t.Fatal("switching away from an image retained its native bitmap")
	}
	tt.Key(a.sidebarShortcutModifiers(), ui.KeyE)
	tt.Type("after-preview")
	waitShortcutInput(t, conn, "after-preview")
	if a.terminals[id] != original || a.fileManagers[id] != nil {
		t.Fatal("preview replaced the shell or prevented returning to it")
	}
}

func waitFilePreviewDisabled(t *testing.T, pane *fileManagerPane) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state := pane.session.Snapshot()
		if state.PreviewDisabled && state.PreviewContent == nil && state.Preview == "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("file manager did not stop its preview")
}

func TestFileManagerPreviewButtonPreservesSelectionAndSession(t *testing.T) {
	for _, tc := range []struct {
		platform, language string
		width              int
		disabled           bool
	}{
		{"linux", domain.LanguageEnglish, 1180, false},
		{"darwin", domain.LanguageEnglish, 1000, false},
		{"windows", domain.LanguageChinese, 760, true},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			dir := t.TempDir()
			writeFilePreviewImage(t, filepath.Join(dir, "a.png"))
			if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("# Still selected"), 0o600); err != nil {
				t.Fatal(err)
			}
			a, conn := testFileManagerApp(t, dir)
			a.WindowOptions(tc.platform)
			a.Settings.Language, a.Settings.FilePreviewDisabled = tc.language, tc.disabled
			a.ApplyLanguage()
			id, shell := a.Active, a.terminals[a.Active]
			a.openFileManager(id)
			pane := waitManager(t, a, id)
			tt := ui.NewTester(a.View, tc.width, 760)
			if !tc.disabled {
				waitFilePreview(t, tt, pane, filemanager.PreviewImage)
				if pane.previewBitmap == nil {
					t.Fatal("image preview did not allocate its bitmap")
				}
				if err := tt.Click(a.T("Hide preview")); err != nil {
					t.Fatal(err)
				}
			}
			waitFilePreviewDisabled(t, pane)
			tt.Frame()
			if _, ok := tt.Find(a.T("File preview")); ok || pane.preview != nil || pane.previewBitmap != nil {
				t.Fatal("hiding the preview retained the pane or its resources")
			}
			list, ok := tt.Find(a.T("File manager"))
			button, buttonOK := tt.Find(a.T("Show preview"))
			if !ok || !buttonOK || button.X < 0 || button.X+button.W > float32(tc.width) ||
				!tt.Focused(a.T("File manager")) {
				t.Fatal("the preview button is clipped or the file list lost keyboard focus")
			}
			// Space selects in place; movement is explicit even while preview is hidden.
			tt.Type(" yj ")
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				state := pane.session.Snapshot()
				if state.Cursor == 1 && len(state.Selected) == 2 && state.Clipboard == 1 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			state := pane.session.Snapshot()
			if state.Cursor != 1 || len(state.Selected) != 2 || state.Clipboard != 1 || state.PreviewContent != nil {
				t.Fatal("selection, clipboard or hidden preview changed unexpectedly")
			}
			pane.previewPercent = 62
			for range 2 {
				if err := tt.Click(a.T("Show preview")); err != nil {
					t.Fatal(err)
				}
				preview := waitFilePreview(t, tt, pane, filemanager.PreviewMarkdown)
				narrowList, ok := tt.Find(a.T("File manager"))
				if !ok || narrowList.W >= list.W*0.8 || preview.Name != "b.md" ||
					!tt.HasText("Still selected") || !tt.Focused(a.T("File manager")) {
					t.Fatal("showing the preview did not restore the current file, split layout or input focus")
				}
				if err := tt.Click(a.T("Hide preview")); err != nil {
					t.Fatal(err)
				}
				waitFilePreviewDisabled(t, pane)
				tt.Frame()
			}
			state = pane.session.Snapshot()
			if state.Cursor != 1 || len(state.Selected) != 2 || state.Clipboard != 1 ||
				state.Path != dir || pane.previewPercent != 62 || a.fileManagers[id] != pane ||
				a.terminals[id] != shell || a.Settings.FilePreviewDisabled != tc.disabled {
				t.Fatal("preview toggles changed the file state, live shell or saved default")
			}
			waitShortcutInput(t, conn, "")
			// Reopening honors the default instead of the previous instance's toggle.
			a.update(func() {
				a.closeFileManager(id)
				a.openFileManager(id)
			})
			reopened := waitManager(t, a, id)
			if reopened.previewDisabled != tc.disabled {
				t.Fatal("a local preview toggle changed the default for future managers")
			}
		})
	}
}

func TestFilePreviewSettingsSwitchAndRestore(t *testing.T) {
	for _, language := range []string{domain.LanguageEnglish, domain.LanguageChinese} {
		t.Run(language, func(t *testing.T) {
			dir := t.TempDir()
			writeFilePreviewImage(t, filepath.Join(dir, "a.png"))
			if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("# Current selection"), 0o600); err != nil {
				t.Fatal(err)
			}
			a, conn := testFileManagerApp(t, dir)
			a.Settings.Language, a.Settings.RestoreSessions = language, false
			a.ApplyLanguage()
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a.store = s
			id, shell := a.Active, a.terminals[a.Active]
			a.openFileManager(id)
			pane := waitManager(t, a, id)
			tt := ui.NewTester(a.View, 1180, 760)
			waitFilePreview(t, tt, pane, filemanager.PreviewImage)
			list, ok := tt.Find(a.T("File manager"))
			if !ok || pane.previewBitmap == nil {
				t.Fatal("default file preview did not load")
			}
			pane.previewPercent = 62
			// Exercise the actual settings switch, including its localized label.
			toggle := func() {
				t.Helper()
				if err := tt.Click(a.T("Settings")); err != nil {
					t.Fatal(err)
				}
				label := a.T("Enable file previews")
				bounds, ok := tt.Find(label)
				if !ok {
					t.Fatal("settings contain no file preview switch")
				}
				tt.Scroll(1140, 500, 0, bounds.Y-350)
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				a.Section = SectionHosts
				tt.Frame()
			}
			toggle()
			waitFilePreviewDisabled(t, pane)
			if !a.Settings.FilePreviewDisabled || pane.preview != nil || pane.previewBitmap != nil {
				t.Fatal("disabling previews retained native preview resources")
			}
			if _, ok := tt.Find(a.T("File preview")); ok {
				t.Fatal("the disabled preview is still visible")
			}
			wideList, ok := tt.Find(a.T("File manager"))
			if !ok || wideList.W < list.W*1.8 {
				t.Fatalf("file list did not use the released preview space: before=%+v after=%+v", list, wideList)
			}
			tt.Key(0, ui.KeyDown)
			deadline := time.Now().Add(3 * time.Second)
			for pane.session.Snapshot().Cursor != 1 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if pane.session.Snapshot().Cursor != 1 {
				t.Fatal("the file list lost keyboard focus after disabling previews")
			}
			restored := New()
			defer restored.CloseAll()
			if err := restored.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			if !restored.Settings.FilePreviewDisabled {
				t.Fatal("relaunch did not restore the disabled preview preference")
			}
			toggle()
			p := waitFilePreview(t, tt, pane, filemanager.PreviewMarkdown)
			if a.Settings.FilePreviewDisabled || p.Name != "b.md" || !tt.HasText("Current selection") ||
				pane.previewPercent != 62 || a.fileManagers[id] != pane || a.terminals[id] != shell {
				t.Fatal("re-enabling previews lost the selection, split ratio or live session")
			}
			saved, _, err := s.Load()
			if err != nil || saved.Settings.FilePreviewDisabled {
				t.Fatalf("re-enabled preference was not saved: %v", err)
			}
			// Newly opened managers also honor a disabled preference.
			if err := a.SetFilePreviewEnabled(false); err != nil {
				t.Fatal(err)
			}
			a.update(func() {
				a.closeFileManager(id)
				a.openFileManager(id)
			})
			waitFilePreviewDisabled(t, waitManager(t, a, id))
			tt.Frame()
			if _, ok := tt.Find(a.T("File preview")); ok {
				t.Fatal("a new file manager ignored the saved preview preference")
			}
			conn.mu.Lock()
			sent := conn.sent
			conn.mu.Unlock()
			if sent != "" {
				t.Fatalf("file manager interactions leaked input into the shell: %q", sent)
			}
		})
	}
}

func TestFileManagerImagePreviewSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name, platform, language string
		width                    int
		dark                     bool
	}{
		{"file-manager-image-linux-dark.png", "linux", domain.LanguageEnglish, 1180, true},
		{"file-manager-image-macos-light.png", "darwin", domain.LanguageEnglish, 1000, false},
		{"file-manager-image-windows-zh-narrow.png", "windows", domain.LanguageChinese, 760, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFilePreviewImage(t, filepath.Join(dir, "Palette.png"))
			a, _ := testFileManagerApp(t, dir)
			a.WindowOptions(tc.platform)
			a.Settings.Language, a.Dark = tc.language, tc.dark
			a.ApplyLanguage()
			a.openFileManager(a.Active)
			pane := waitManager(t, a, a.Active)
			tt := ui.NewTesterWith(a.View, tc.width, 760, ui.TesterOptions{Dark: tc.dark})
			waitFilePreview(t, tt, pane, filemanager.PreviewImage)
			bounds, ok := tt.Find(a.T("Image preview of %s", "Palette.png"))
			if !ok || bounds.W <= 0 || bounds.H <= 0 || bounds.X+bounds.W > float32(tc.width) {
				t.Fatalf("image preview is clipped outside its window: %+v", bounds)
			}
			tt.SetSize(tc.width-60, 600)
			tt.SetSize(tc.width, 760)
			if a.fileManagers[a.Active] != pane || pane.session.CurrentPreview().Kind != filemanager.PreviewImage {
				t.Fatal("window resizing discarded the preview")
			}
			file, err := os.Create(filepath.Join("testdata", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, tt.Image()); err != nil {
				file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
