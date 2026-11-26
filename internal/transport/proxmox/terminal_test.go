package proxmox

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestTerminalPreservesOutputAndResizesAfterTicketRequest(t *testing.T) {
	const ticket = "PVEVNC:test+ticket/="
	const user = "operator@pve!netdog"
	const path = "/api2/json/nodes/pve-b/lxc/102/"
	finished := make(chan error, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken="+user+"=test-secret" {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case path + "termproxy":
			if r.Method != http.MethodPost {
				t.Error("expected a termproxy POST")
			}
			_, _ = io.WriteString(w, `{"data":{"user":"`+user+`","ticket":"`+ticket+`","port":5902}}`)
		case path + "vncwebsocket":
			if r.URL.Query().Get("port") != "5902" || r.URL.Query().Get("vncticket") != ticket {
				t.Error("upgrade did not use the proxy ticket")
			}
			finished <- func() error {
				conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
				if err != nil {
					return err
				}
				defer conn.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				expect := func(packet string) error {
					kind, data, err := conn.Read(ctx)
					if err == nil && (kind != websocket.MessageBinary || string(data) != packet) {
						return errors.New("unexpected binary terminal packet")
					}
					return err
				}
				if err := expect(user + ":" + ticket + "\n"); err != nil {
					return err
				}
				for _, chunk := range []string{"O", "Klogin: "} {
					if err := conn.Write(ctx, websocket.MessageBinary, []byte(chunk)); err != nil {
						return err
					}
				}
				if err := expect("1:100:32:"); err != nil {
					return err
				}
				return expect("0:4:中\r")
			}()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(testConnection(server), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	terminal, err := client.OpenTerminal(ctx, Resource{Node: "pve-b", Type: "lxc", VMID: 102})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	output := make([]byte, len("login: "))
	if _, err := io.ReadFull(terminal, output); err != nil || string(output) != "login: " {
		t.Fatalf("output next to the acknowledgement was lost: %q (%v)", output, err)
	}
	if err := terminal.Resize(100, 32); err != nil {
		t.Fatal(err)
	}
	if count, err := terminal.Write([]byte("中\r")); err != nil || count != 4 {
		t.Fatalf("wrote %d bytes: %v", count, err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}
