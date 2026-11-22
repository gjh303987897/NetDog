package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestUploadCreatesAndUpdatesGist(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		name := fileName
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(gist{Files: map[string]gistFile{legacyFileName: {}}})
			return
		}
		if r.Method == http.MethodPatch {
			name = legacyFileName
		}
		var payload struct {
			Files map[string]struct {
				Content string `json:"content"`
			} `json:"files"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		var state store.State
		if err := json.Unmarshal([]byte(payload.Files[name].Content), &state); err != nil {
			t.Fatal(err)
		}
		if len(state.Hosts) != 1 || state.Hosts[0].Label != "One" {
			t.Errorf("state = %+v", state)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"gist-1"}`))
	}))
	defer server.Close()

	client := &Client{Token: "token", Server: server.URL}
	state := store.State{Hosts: []domain.Host{{ID: "one", Label: "One"}}}
	id, err := client.Upload(context.Background(), state)
	if err != nil {
		t.Fatal(err)
	}
	if id != "gist-1" {
		t.Fatalf("id = %q", id)
	}
	client.GistID = id
	if _, err := client.Upload(context.Background(), state); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "POST /gists,GET /gists/gist-1,PATCH /gists/gist-1" {
		t.Fatalf("methods = %v", methods)
	}
}

func TestDownload(t *testing.T) {
	state := store.State{Hosts: []domain.Host{{ID: "one", Label: "One"}}}
	data, _ := json.Marshal(state)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(gist{
			UpdatedAt: time.Unix(100, 0),
			Files:     map[string]gistFile{legacyFileName: {Content: string(data)}},
		})
	}))
	defer server.Close()
	got, _, err := (&Client{Token: "token", GistID: "gist-1", Server: server.URL}).Download(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hosts) != 1 || got.Hosts[0].ID != "one" {
		t.Fatalf("state = %+v", got)
	}
}
