package proxmox

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"
)

var ErrConsolePermission = errors.New("The Proxmox user and API token need VM.Console on this virtual machine.")

// OpenConsole creates the QEMU proxy and upgrades an authenticated connection
// to the same HTTPS origin. Neither the ticket nor any raw URL error escapes.
func (c *Client) OpenConsole(ctx context.Context, guest Resource) (stream io.ReadWriteCloser, password string, err error) {
	path, err := guestPath(guest)
	if err != nil || guest.Type != "qemu" {
		return nil, "", ErrResponse
	}
	var proxy struct {
		Port     int    `json:"port"`
		Ticket   string `json:"ticket"`
		Password string `json:"password"`
	}
	_, err = c.request(ctx, http.MethodPost, path+"/vncproxy", nil, url.Values{"websocket": {"1"}}, 64<<10, &proxy)
	if errors.Is(err, ErrPermission) {
		return nil, "", ErrConsolePermission
	}
	if err != nil {
		return nil, "", err
	}
	if len(proxy.Password) > 512 {
		return nil, "", ErrResponse
	}
	conn, err := c.dialConsole(ctx, path, proxy.Port, proxy.Ticket)
	if err != nil {
		return nil, "", err
	}
	conn.SetReadLimit(64 << 20)
	// Current PVE releases return the VNC password separately. Older
	// releases use the ticket itself as the VNC password as well.
	if proxy.Password == "" {
		proxy.Password = proxy.Ticket
	}
	return &consoleStream{conn: conn}, proxy.Password, nil
}

func (c *Client) dialConsole(ctx context.Context, path string, port int, ticket string) (*websocket.Conn, error) {
	if port < 5900 || port > 5999 || ticket == "" || len(ticket) > 512 {
		return nil, ErrResponse
	}
	address := c.endpoint
	address.Path = "/api2/json" + path + "/vncwebsocket"
	address.RawQuery = url.Values{"port": {strconv.Itoa(port)}, "vncticket": {ticket}}.Encode()
	headers := http.Header{"Authorization": {c.auth}}
	conn, response, err := websocket.Dial(ctx, address.String(), &websocket.DialOptions{
		HTTPClient: c.http, HTTPHeader: headers, Subprotocols: []string{"binary"},
	})
	if err != nil {
		var certErr *tls.CertificateVerificationError
		switch {
		case ctx.Err() != nil:
			err = ctx.Err()
		case errors.As(err, &certErr):
			err = ErrTLS
		case response == nil:
			err = ErrConnection
		case response.StatusCode == http.StatusUnauthorized:
			err = ErrAuthentication
		case response.StatusCode == http.StatusForbidden:
			err = ErrConsolePermission
		default:
			err = HTTPError{Status: response.StatusCode}
		}
		return nil, err
	}
	return conn, nil
}

type consoleStream struct {
	conn     *websocket.Conn
	incoming io.Reader
}

func (s *consoleStream) Read(b []byte) (int, error) {
	for {
		if s.incoming == nil {
			kind, reader, err := s.conn.Reader(context.Background())
			if err != nil {
				if websocket.CloseStatus(err) != -1 {
					err = io.EOF
				}
				return 0, err
			}
			if kind != websocket.MessageBinary {
				return 0, ErrResponse
			}
			s.incoming = reader
		}
		n, err := s.incoming.Read(b)
		if err == io.EOF {
			s.incoming = nil
			if n == 0 {
				continue
			}
			err = nil
		}
		return n, err
	}
}

func (s *consoleStream) Write(b []byte) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.conn.Write(ctx, websocket.MessageBinary, b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (s *consoleStream) Close() error { return s.conn.CloseNow() }
