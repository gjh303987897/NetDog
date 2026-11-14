package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer key" {
			t.Fatalf("request = %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["model"] != "model" {
			t.Fatalf("model = %v", payload["model"])
		}
		_ = json.NewEncoder(w).Encode(response{Choices: []struct {
			Message Message `json:"message"`
		}{{Message: Message{Role: "assistant", Content: "hello"}}}})
	}))
	defer server.Close()
	client := &Client{APIKey: "key", BaseURL: server.URL, Model: "model"}
	message, err := client.Complete(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if message.Content != "hello" {
		t.Fatalf("message = %+v", message)
	}
}

func TestParseArguments(t *testing.T) {
	args, err := ParseArguments(ToolCall{Function: FunctionCall{Arguments: `{"path":"/srv"}`}})
	if err != nil || args["path"] != "/srv" {
		t.Fatalf("args = %v, %v", args, err)
	}
}

func TestStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"type\":\"function\",\"function\":{\"name\":\"hosts.list\",\"arguments\":\"{}\"}}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()
	var deltas string
	message, err := (&Client{APIKey: "key", BaseURL: server.URL}).Stream(
		context.Background(),
		[]Message{{Role: "user", Content: "hi"}},
		nil,
		func(delta string) { deltas += delta },
	)
	if err != nil {
		t.Fatal(err)
	}
	if message.Content != "hello" || deltas != "hello" || len(message.ToolCalls) != 1 || message.ToolCalls[0].Function.Name != "hosts.list" {
		t.Fatalf("message=%+v deltas=%q", message, deltas)
	}
}
