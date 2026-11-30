//go:build !android && !ios

package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
)

func TestDesktopComposePSUsesTheTerminalViewport(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	id := a.Active
	term := a.terminals[id]
	a.watchTerminalExtensions(id, term)
	a.requestPaneFocus(id)
	tt := ui.NewTester(a.View, 900, 780)
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	cols, rows := term.Size()
	if _, err := conn.writer.Write([]byte(composePSFixture)); err != nil {
		t.Fatal(err)
	}
	waitTerminalExtension(t, a, func() bool {
		view := a.terminalExtensions[id].lens
		return view != nil && view.Compose != nil
	})
	tt.Frame()
	assertComposeOutput(t, tt, original)
	if w, h := term.Size(); w != cols || h != rows {
		t.Fatalf("formatting resized the PTY from %dx%d to %dx%d", cols, rows, w, h)
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Unhealthy ·") || !strings.Contains(term.Text(), "Up 2 seconds (unhealthy)") {
		t.Fatal("returning to the original terminal lost the raw Compose table")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutTerminalOutput])
	assertComposeOutput(t, tt, original)
	tt.Type("q")
	if tt.HasText("Unhealthy ·") || a.terminals[id] != term {
		t.Fatal("typing did not return to the same terminal")
	}
	waitShortcutInput(t, conn, "q")
}

func TestTerminalLensShowsCompletedCommandsAndKeepsOriginalTerminal(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	tt := ui.NewTester(a.View, 1200, 780)
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	cols, rows := term.Size()
	term.Feed([]byte("dev$ git status\r\nOn branch demo\r\nChanges not staged for commit:\r\n\tmodified:   changed.go\r\ndev$ "))
	waitLens := func(title string) {
		t.Helper()
		waitTerminalExtension(t, a, func() bool {
			view := a.extension("one").lens
			return view != nil && view.open && view.Title == title
		})
	}
	waitLens("git status")

	tt.Frame()
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("Git status group missing from the terminal Lens")
	}
	formatted, ok := tt.Find("Formatted terminal output")
	newCols, newRows := term.Size()
	if !ok || original != formatted || cols != newCols || rows != newRows {
		t.Fatalf("formatted output did not take over the original viewport without resizing the PTY: terminal=%+v formatted=%+v, grid=%dx%d => %dx%d", original, formatted, cols, rows, newCols, newRows)
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Unstaged (1)") || a.terminals["one"] != term {
		t.Fatal("closing the Lens should restore the original terminal")
	}
	chooseTabMenuItem(t, tt, "Local Terminal", "Show Lens")
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("could not restore the last Lens result")
	}

	term.Feed([]byte("docker ps\r\nCONTAINER ID   IMAGE   COMMAND   CREATED   STATUS   PORTS   NAMES\r\ndev$ "))
	waitLens("docker ps")
	tt.Frame()
	if !tt.HasText("No containers listed.") || tt.HasText("Unstaged (1)") {
		t.Fatal("the latest completed Docker command should replace the Git Lens")
	}
	term.Feed([]byte("\x1b[?1049hFull-screen program"))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").lens == nil })
	tt.Frame()
	if _, ok := tt.Find("Formatted terminal output"); ok {
		t.Fatal("a stale result hid the full-screen program")
	}
	_ = a.SetTerminalOutputEnabled(false)
	tt.Frame()
	if tt.HasText("No containers listed.") || tt.HasText("Lens") || a.terminals["one"] != term {
		t.Fatal("disabling formatted output should remove its view and preserve the terminal")
	}
}

func TestTerminalLensRendersDirectoryAndFilesystemResults(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	tt := ui.NewTesterWith(a.View, 1000, 760, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	for _, fixture := range []struct {
		command, output string
		labels          []string
	}{
		{"ls -a", ".  ..  .hidden  another file\r\n", []string{".hidden  another file"}},
		{"ls -al", "total 4\r\n-rw-r--r-- 1 admin staff 25 Nov 30 10:21 'another file'\r\n",
			[]string{"'another file'", "Owner: admin", "-rw-r--r--"}},
		{"df -lh", "Filesystem Size Used Avail Use% Mounted on\r\n/dev/vda1 20G 19G 1G 95% /mount here\r\n",
			[]string{"/mount here", "95% used", "Total: 20G", "Used: 19G", "Available: 1G"}},
	} {
		prompt := "dev$ "
		if fixture.command != "ls -a" {
			prompt = ""
		}
		term.Feed([]byte(prompt + fixture.command + "\r\n" + fixture.output + "dev$ "))
		waitTerminalExtension(t, a, func() bool {
			lens := a.extension("one").lens
			return lens != nil && lens.Title == fixture.command
		})
		tt.Frame()
		formatted, found := tt.Find("Formatted terminal output")
		if !found || formatted != original {
			t.Fatalf("%s: formatted view did not match terminal viewport: %+v", fixture.command, formatted)
		}
		for _, label := range fixture.labels {
			if !tt.HasText(label) {
				t.Errorf("%s: formatted view is missing %q", fixture.command, label)
			}
		}
	}
	bar, ok := tt.Find("Disk space usage")
	if !ok || bar.W < 100 || bar.H < 5 {
		t.Fatalf("missing capacity bar: %+v", bar)
	}
	img := tt.Image()
	sampleBar := func(fraction float32) [4]uint8 {
		pixel := img.RGBAAt(int(bar.X+bar.W*fraction), int(bar.Y+bar.H/2))
		return [4]uint8{pixel.R, pixel.G, pixel.B, pixel.A}
	}
	if sampleBar(0.2) != sampleBar(0.9) || sampleBar(0.9) == sampleBar(0.975) {
		t.Fatalf("capacity bar %v drawn with samples %v, %v, %v", bar, sampleBar(0.2), sampleBar(0.9), sampleBar(0.975))
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("95% used") || !strings.Contains(term.Text(), "95% /mount here") {
		t.Fatal("switching back did not restore the original filesystem report")
	}
}

func TestTerminalLensVisualReportsFitNarrowPanes(t *testing.T) {
	a := terminalOutputApp(t)
	for _, fixture := range []struct {
		command, output, indicator, text string
	}{
		{"free -h", "total used free shared buff/cache available\nMem: 16Gi 5Gi 3Gi 1Gi 7Gi 12Gi\nSwap: 0B 0B 0B",
			"Available memory", "Swap total is zero."},
		{"du -h -d 1 /var", "4G\t/var/log\n1G\t/var/cache\n5G\t/var",
			"Size comparison for /var/cache", "Subtotal for /var"},
		{"ping -c 10 localhost", "10 packets transmitted, 8 received, 20% packet loss\nrtt min/avg/max/mdev = 1/2/3/1 ms",
			"Packets received", "Packet loss: 20%"},
		{"git diff --numstat", "5\t2\ta.txt\n2\t1\tb.txt\n-\t-\timage.png",
			"Changed lines in a.txt, +5 and −2", "Binary file"},
		{"systemctl status demo", "○ demo.service - Demo\n     Active: active (exited)\n     Loaded: loaded (/etc/systemd/system/demo.service; enabled; preset: enabled)",
			"", "Active state: active (exited)"},
	} {
		t.Run(fixture.command, func(t *testing.T) {
			lens := terminaloutput.InspectLens("dev$ " + fixture.command + "\n" + fixture.output + "\ndev$ ")
			if lens == nil {
				t.Fatal("result was not recognized")
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				ui.Column(c).FillWidth().Gap(8).Children(func() { a.terminalLensResult(c, lens) })
			}, 340, 530, ui.TesterOptions{Dark: true, Preferences: ui.Preferences{ReduceMotion: true, HighContrast: true}})
			if !tt.HasText(fixture.text) {
				t.Fatalf("missing %q", fixture.text)
			}
			if fixture.indicator != "" {
				bar, found := tt.Find(fixture.indicator)
				if !found || bar.W < 100 || bar.X < 0 || bar.X+bar.W > 340 {
					t.Fatalf("indicator does not fit the pane: %+v", bar)
				}
				if fixture.command == "git diff --numstat" {
					img := tt.Image()
					y := int(bar.Y + bar.H/2)
					first := img.RGBAAt(int(bar.X+bar.W*0.2), y)
					second := img.RGBAAt(int(bar.X+bar.W*0.9), y)
					if first == second {
						t.Fatal("Git additions and removals were drawn with the same color")
					}
				}
			}
		})
	}
}

func TestDesktopCommandReportPreservesTheTerminal(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	id := a.Active
	term := a.terminals[id]
	a.watchTerminalExtensions(id, term)
	a.requestPaneFocus(id)
	tt := ui.NewTester(a.View, 900, 780)
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	if _, err := conn.writer.Write([]byte(commandReportFixture)); err != nil {
		t.Fatal(err)
	}
	waitTerminalExtension(t, a, func() bool {
		view := a.terminalExtensions[id].lens
		return view != nil && view.Report != nil
	})
	tt.Frame()
	assertGrepReport(t, tt, original)
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if _, shown := tt.Find("Formatted terminal output"); shown || !strings.Contains(term.Text(), "logs/app log:7:request timeout") {
		t.Fatal("the button did not restore the original output")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutTerminalOutput])
	assertGrepReport(t, tt, original)
	tt.Type("q")
	if _, shown := tt.Find("Formatted terminal output"); shown || a.terminals[id] != term {
		t.Fatal("typing did not return to the same terminal")
	}
	waitShortcutInput(t, conn, "q")
}
