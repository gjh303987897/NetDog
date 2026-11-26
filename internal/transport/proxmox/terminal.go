package proxmox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

var ErrTerminalAuth = errors.New("The Proxmox terminal proxy rejected its ticket. Try the browser console if this server does not support API token logins for LXC consoles.")

// OpenTerminal connects the LXC termproxy to a native terminal. The port in
// the ticket is used only in the same-origin WebSocket query.
func (c *Client) OpenTerminal(ctx context.Context, guest Resource) (*Terminal, error) {
	path, err := guestPath(guest)
	if err != nil || guest.Type != "lxc" {
		return nil, ErrResponse
	}
	var proxy struct {
		Port   int    `json:"port"`
		Ticket string `json:"ticket"`
		User   string `json:"user"`
	}
	_, err = c.request(ctx, http.MethodPost, path+"/termproxy", nil, url.Values{}, 64<<10, &proxy)
	if err != nil {
		return nil, err
	}
	if proxy.User == "" || len(proxy.User) > 512 || strings.ContainsAny(proxy.User, ":\x00\r\n") ||
		strings.ContainsAny(proxy.Ticket, "\x00\r\n") {
		return nil, ErrResponse
	}
	conn, err := c.dialConsole(ctx, path, proxy.Port, proxy.Ticket)
	if err != nil {
		if errors.Is(err, ErrConsolePermission) {
			err = ErrPermission
		}
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	if err := conn.Write(ctx, websocket.MessageBinary, []byte(proxy.User+":"+proxy.Ticket+"\n")); err != nil {
		_ = conn.CloseNow()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrConnection
	}
	stream := consoleStream{conn: conn}
	// "OK" is a byte prefix. Terminal output can arrive in the same
	// WebSocket message or the prefix can span two reads from the proxy.
	for prefix := []byte("OK"); len(prefix) != 0; {
		kind, data, err := conn.Read(ctx)
		n := min(len(prefix), len(data))
		if err != nil || kind != websocket.MessageBinary || !bytes.Equal(prefix[:n], data[:n]) {
			_ = conn.CloseNow()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrTerminalAuth
		}
		prefix = prefix[n:]
		if len(data) > n {
			stream.incoming = bytes.NewReader(data[n:])
		}
	}
	lifetime, cancel := context.WithCancel(context.Background())
	t := &Terminal{stream: stream, cancel: cancel}
	go t.keepAlive(lifetime)
	return t, nil
}

type Terminal struct {
	stream consoleStream
	cancel context.CancelFunc
}

func (t *Terminal) Read(p []byte) (int, error) {
	n, err := t.stream.Read(p)
	if err != nil {
		_ = t.Close()
	}
	return n, err
}

func (t *Terminal) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		// Split large pastes into bounded chunks. Length is in bytes.
		n := min(len(p), 4096)
		packet := append([]byte("0:"+strconv.Itoa(n)+":"), p[:n]...)
		if _, err := t.stream.Write(packet); err != nil {
			return written, err
		}
		written, p = written+n, p[n:]
	}
	return written, nil
}

func (t *Terminal) Resize(cols, rows int) error {
	cols, rows = max(1, min(cols, 65535)), max(1, min(rows, 65535))
	_, err := t.stream.Write(fmt.Appendf(nil, "1:%d:%d:", cols, rows))
	return err
}

func (t *Terminal) keepAlive(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := t.stream.Write([]byte("2")); err != nil {
				_ = t.Close()
				return
			}
		}
	}
}

func (t *Terminal) Close() error {
	t.cancel()
	return t.stream.Close()
}
