package proxmox

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestConsoleRequestsTicketAndUsesSameAuthenticatedHTTPSOrigin(t *testing.T) {
	const token = "PVEAPIToken=operator@pve!netdog=test-secret"
	const ticket = "PVEVNC:some+ticket/with=symbols"
	const pass = "RFB-pass"
	const path = "/api2/json/nodes/pve-a/qemu/101/"
	confirmed := make(chan error, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case path + "vncproxy":
			if r.Method != http.MethodPost || r.FormValue("websocket") != "1" {
				t.Error("ticket must be requested with WebSocket mode enabled")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"ticket":"`+ticket+`","port":5907,"password":"`+pass+`"}}`)
		case path + "vncwebsocket":
			if r.Method != http.MethodGet || r.URL.Query().Get("port") != "5907" || r.URL.Query().Get("vncticket") != ticket {
				t.Error("WebSocket upgrade must use the freshly returned port and ticket")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
			if err != nil {
				confirmed <- err
				return
			}
			defer ws.CloseNow()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			for _, chunk := range []string{"RFB ", "003.", "008\n"} {
				if err := ws.Write(ctx, websocket.MessageBinary, []byte(chunk)); err != nil {
					confirmed <- err
					return
				}
			}
			kind, got, err := ws.Read(ctx)
			if err == nil && (kind != websocket.MessageBinary || string(got) != "RFB 003.008\n") {
				err = errors.New("wrong RFB response over the upgraded stream")
			}
			confirmed <- err
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := New(testConnection(server), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	guest := Resource{Type: "qemu", VMID: 101, Node: "pve-a"}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	stream, password, err := client.OpenConsole(ctx, guest)
	cancel() // The request deadline must not end an established console.
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if password != pass {
		t.Fatal("the RFB password must come from the proxy's password field")
	}
	buf := make([]byte, 12)
	if _, err := io.ReadFull(stream, buf); err != nil || string(buf) != "RFB 003.008\n" {
		t.Fatalf("fragmented binary stream = %q, %v", buf, err)
	}
	if _, err := stream.Write(buf); err != nil {
		t.Fatal(err)
	}
	if err := <-confirmed; err != nil {
		t.Fatal(err)
	}
}

func TestConsolePermissionAndTicketRedaction(t *testing.T) {
	const ticket = "test-ticket-should-stay-private"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/102/"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasSuffix(r.URL.Path, "vncproxy"):
			_, _ = io.WriteString(w, `{"data":{"ticket":"`+ticket+`","port":5907}}`)
		default:
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		}
	}))
	defer server.Close()
	client, err := New(testConnection(server), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, _, err := client.OpenConsole(t.Context(), Resource{Node: "pve", Type: "qemu", VMID: 102}); !errors.Is(err, ErrConsolePermission) {
		t.Fatalf("expected actionable permission failure, got %v", err)
	}
	_, _, err = client.OpenConsole(t.Context(), Resource{Node: "pve", Type: "qemu", VMID: 103})
	var failure HTTPError
	if !errors.As(err, &failure) || failure.Status != http.StatusTemporaryRedirect || strings.Contains(err.Error(), ticket) {
		t.Fatalf("unexpected upgrade error: %v", err)
	}
	if _, _, err := client.OpenConsole(t.Context(), Resource{Node: "pve", Type: "lxc", VMID: 104}); !errors.Is(err, ErrResponse) {
		t.Fatalf("containers must not be sent to the QEMU API: %v", err)
	}
}
