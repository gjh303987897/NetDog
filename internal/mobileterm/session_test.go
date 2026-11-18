package mobileterm

import (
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
