package mobileterm

import (
	"image/color"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

type testPTY struct {
	net.Conn
	sizes chan [2]int
}

func (p *testPTY) Resize(cols, rows int) error {
	p.sizes <- [2]int{cols, rows}
	return nil
}

func TestPTYScreenAndInput(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	if err := server.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	pty := &testPTY{Conn: client, sizes: make(chan [2]int, 1)}
	changed, ended := make(chan struct{}, 4), make(chan error, 1)
	s := New(pty, 50, func() { changed <- struct{}{} }, func(err error) { ended <- err })
	defer s.Close()
	s.Resize(40, 12)
	select {
	case size := <-pty.sizes:
		if size != [2]int{40, 12} {
			t.Fatal(size)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("PTY resize not delivered")
	}
	if _, err := io.WriteString(server, "\x1b[31mR\x1b[0m中文\x1b[?1h\x1b[?2004h"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("PTY output did not reach the emulator")
	}
	frame := s.Frame(0)
	line := frame.Lines[0]
	if len(frame.Lines) != 12 || len(line) != 3 || line[0].FG == nil || line[1].Text != "中" || line[1].Width != 2 || line[2].Col != 3 {
		t.Fatalf("unexpected screen: %+v", frame)
	}
	s.Key(Up, 0)
	s.Key('c', Ctrl)
	s.Text("a\nb")
	want := "\x1bOA\x03\x1b[200~a\rb\x1b[201~"
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(server, buf); err != nil || string(buf) != want {
		t.Fatalf("PTY input = %q, %v", buf, err)
	}
	if _, err := io.WriteString(server, strings.Repeat("\r\n", 15)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("PTY scrollback did not update")
	}
	if frame := s.Frame(50); frame.Offset == 0 || frame.CursorVisible {
		t.Fatalf("scrollback not shown: %+v", frame)
	}
	server.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("PTY closure did not finish session")
	}
}

func TestFrameAppearanceSwitchPreservesProgramBackground(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	s := New(&testPTY{Conn: client, sizes: make(chan [2]int, 1)}, 10, nil, nil)
	defer s.Close()
	white, black := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 0, 255}
	s.write([]byte("\x1b[7mX\x1b[0m"))
	light := s.FrameWithColors(0, black, white)
	if !light.DefaultBG || light.BG != white || light.Lines[0][0].BG != black {
		t.Fatalf("light default and reverse video: %+v, %+v", light.BG, light.Lines[0][0])
	}
	s.write([]byte("\x1b]11;#ffffff\x07"))
	if frame := s.FrameWithColors(0, white, black); frame.DefaultBG || frame.BG == black {
		t.Fatalf("OSC 11 background was overwritten: %+v", frame.BG)
	}
	s.write([]byte("\x1b]111\x07\x1b[?1049h"))
	if frame := s.FrameWithColors(0, black, white); !frame.DefaultBG || frame.BG != white || !frame.Alternate {
		t.Fatalf("reset background and alt-screen: %+v", frame)
	}
	if frame := s.FrameWithColors(0, white, black); frame.BG != black || light.BG != white {
		t.Fatal("switching the default mutated the previous frame")
	}
}
