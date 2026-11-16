package app

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"netcatty/internal/domain"
)

type bridge struct {
	token string
	addr  string
	http  *http.Server
}

// StartBridge serves a token-protected localhost control API and writes its
// discovery file for the CLI.
func (a *App) StartBridge(dir string) error {
	if a.bridge != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		listener.Close()
		return err
	}
	b := &bridge{token: base64.RawURLEncoding.EncodeToString(tokenBytes), addr: listener.Addr().String()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", a.bridgeAuth(b, a.bridgeStatus))
	mux.HandleFunc("GET /hosts", a.bridgeAuth(b, a.bridgeHosts))
	mux.HandleFunc("POST /hosts/{id}/open", a.bridgeAuth(b, a.bridgeOpen))
	mux.HandleFunc("GET /terminal/read", a.bridgeAuth(b, a.bridgeRead))
	mux.HandleFunc("POST /terminal/send", a.bridgeAuth(b, a.bridgeSend))
	mux.HandleFunc("POST /terminal/markdown", a.bridgeAuth(b, a.bridgeMarkdown))
	mux.HandleFunc("GET /sftp/list", a.bridgeAuth(b, a.bridgeList))
	mux.HandleFunc("GET /sftp/read", a.bridgeAuth(b, a.bridgeReadFile))
	b.http = &http.Server{Handler: mux}
	a.bridge = b
	go func() { _ = b.http.Serve(listener) }()
	data, _ := json.Marshal(map[string]string{"address": b.addr, "token": b.token})
	path := filepath.Join(dir, "bridge.json")
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		a.bridge = nil
		_ = b.http.Close()
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (a *App) bridgeMarkdown(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string `json:"session"`
		Name    string `json:"name"`
		Text    string `json:"text"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid Markdown request", http.StatusBadRequest)
		return
	}
	var err error
	id := body.Session
	done := make(chan struct{})
	a.update(func() {
		if id == "" {
			id = a.Active
		}
		err = a.previewMarkdownText(id, body.Name, body.Text)
		close(done)
	})
	select {
	case <-done:
	case <-r.Context().Done():
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "session": id})
}

// StopBridge stops the local control API.
func (a *App) StopBridge() {
	if a.bridge != nil {
		_ = a.bridge.http.Close()
		a.bridge = nil
	}
}

func (a *App) bridgeAuth(b *bridge, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+b.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (a *App) bridgeStatus(w http.ResponseWriter, _ *http.Request) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	writeJSON(w, map[string]any{"version": a.AppVersion(), "sessions": len(a.Sessions), "sftp": a.sftpOpen})
}

func (a *App) bridgeHosts(w http.ResponseWriter, _ *http.Request) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	writeJSON(w, a.Hosts)
}

func (a *App) bridgeOpen(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.stateMu.Lock()
	var host domain.Host
	found := false
	for _, candidate := range a.Hosts {
		if candidate.ID == id {
			host, found = candidate, true
			break
		}
	}
	a.stateMu.Unlock()
	if !found {
		http.Error(w, "host not found", http.StatusNotFound)
		return
	}
	a.OpenHost(host)
	writeJSON(w, map[string]string{"id": a.Active})
}

func (a *App) bridgeRead(w http.ResponseWriter, r *http.Request) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	id := r.URL.Query().Get("session")
	if id == "" {
		id = a.Active
	}
	term := a.terminals[id]
	if term == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	history := term.History()
	if len(history) > 64<<10 {
		history = history[len(history)-(64<<10):]
	}
	writeJSON(w, map[string]string{"session": id, "data": string(history)})
}

func (a *App) bridgeSend(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string `json:"session"`
		Text    string `json:"text"`
		Enter   bool   `json:"enter"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.stateMu.Lock()
	id := body.Session
	if id == "" {
		id = a.Active
	}
	term := a.terminals[id]
	a.stateMu.Unlock()
	if term == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	text := body.Text
	if body.Enter {
		text += "\r"
	}
	term.Send([]byte(text))
	writeJSON(w, map[string]bool{"ok": true})
}

func (a *App) bridgeList(w http.ResponseWriter, r *http.Request) {
	a.stateMu.Lock()
	client := a.sftpClient
	defaultPath := a.sftpPath
	a.stateMu.Unlock()
	if client == nil {
		http.Error(w, "SFTP is not open", http.StatusConflict)
		return
	}
	dir := r.URL.Query().Get("path")
	if dir == "" {
		dir = defaultPath
	}
	entries, err := client.List(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, entries)
}

func (a *App) bridgeReadFile(w http.ResponseWriter, r *http.Request) {
	a.stateMu.Lock()
	client := a.sftpClient
	a.stateMu.Unlock()
	if client == nil {
		http.Error(w, "SFTP is not open", http.StatusConflict)
		return
	}
	remote := r.URL.Query().Get("path")
	if strings.TrimSpace(remote) == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}
	data, err := client.Read(remote, 1<<20)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]string{"path": remote, "data": string(data)})
}

// BridgeAddress formats the discovery file contents for diagnostics.
func (a *App) BridgeAddress() string {
	if a.bridge == nil {
		return ""
	}
	return fmt.Sprintf("%s", a.bridge.addr)
}
