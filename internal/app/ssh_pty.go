package app

import (
	"io"
	"sync"
	"time"

	sshTransport "netdog/internal/transport/ssh"
)

// sshPTY keeps a renderer alive while its remote connection is replaced.
// A single reader drains the old PTY before the new one can supply output.
type sshPTY struct {
	mu      sync.Mutex
	conn    *sshTransport.Conn
	ending  *sshTransport.Conn
	changed chan struct{}
	resize  chan struct{}
	done    chan struct{}
	closed  bool
	cols    int
	rows    int
	reset   []byte
	ended   func(*sshTransport.Conn, int, bool, bool)
	observe func([]byte)
}

func newSSHPTY(observe func([]byte), ended func(*sshTransport.Conn, int, bool, bool)) *sshPTY {
	p := &sshPTY{changed: make(chan struct{}), resize: make(chan struct{}, 1),
		done: make(chan struct{}), ended: ended, observe: observe, cols: 80, rows: 24}
	go p.sendSizes()
	return p
}

func (p *sshPTY) attach(conn *sshTransport.Conn, reconnect bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	p.conn = conn
	if reconnect {
		// End any unfinished escape string, leave the alternate screen, then
		// reset the emulator's modes while retaining its scrollback.
		p.reset = []byte("\x18\x1b[?1049l\x1b[!p\r\n")
	}
	p.signal()
	p.wakeSize()
	go conn.KeepAlive(10*time.Second, 5*time.Second)
	return true
}

func (p *sshPTY) signal() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *sshPTY) size() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cols, p.rows
}

func (p *sshPTY) Read(b []byte) (int, error) {
	for {
		p.mu.Lock()
		conn, changed, closed := p.conn, p.changed, p.closed
		if len(p.reset) != 0 && !closed {
			n := copy(b, p.reset)
			p.reset = p.reset[n:]
			p.mu.Unlock()
			return n, nil
		}
		p.mu.Unlock()
		if closed {
			return 0, io.EOF
		}
		if conn == nil {
			<-changed
			continue
		}
		n, err := conn.Read(b)
		if n > 0 || err == nil {
			if n > 0 && p.observe != nil {
				p.observe(b[:n])
			}
			return n, nil
		}
		// Drop input immediately, even while waiting for the exit status.
		p.mu.Lock()
		if p.conn == conn {
			p.conn = nil
			p.ending = conn
		}
		p.mu.Unlock()
		code, hasCode, lost := conn.TerminalEnd()
		_ = conn.Close()
		p.mu.Lock()
		p.ending = nil
		closed = p.closed
		p.mu.Unlock()
		if closed {
			return 0, io.EOF
		}
		p.ended(conn, code, hasCode, lost)
	}
}

func (p *sshPTY) Write(b []byte) (int, error) {
	p.mu.Lock()
	conn := p.conn
	p.mu.Unlock()
	if conn != nil {
		_, _ = conn.Write(b)
	}
	// Do not retain input here or stop the renderer's input worker when a
	// socket dies. Read owns the disconnect transition.
	return len(b), nil
}

func (p *sshPTY) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cols == cols && p.rows == rows {
		return nil
	}
	p.cols, p.rows = cols, rows
	p.wakeSize()
	return nil
}

func (p *sshPTY) wakeSize() {
	select {
	case p.resize <- struct{}{}:
	default:
	}
}

func (p *sshPTY) sendSizes() {
	for {
		select {
		case <-p.done:
			return
		case <-p.resize:
			p.mu.Lock()
			conn, cols, rows := p.conn, p.cols, p.rows
			p.mu.Unlock()
			if conn != nil {
				_ = conn.Resize(cols, rows)
			}
		}
	}
}

func (p *sshPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	conn := p.conn
	if conn == nil {
		conn = p.ending
	}
	p.conn, p.closed = nil, true
	close(p.done)
	p.signal()
	p.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}
