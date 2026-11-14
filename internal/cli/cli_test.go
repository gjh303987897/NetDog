package cli

import (
	"io"
	"strings"
	"testing"
)

func TestRoute(t *testing.T) {
	method, path, _ := route([]string{"open", "edge-1"})
	if method != "POST" || path != "/hosts/edge-1/open" {
		t.Fatalf("method=%s path=%s", method, path)
	}
	method, path, body := route([]string{"send", "--enter", "hello", "world"})
	if method != "POST" || path != "/terminal/send" {
		t.Fatalf("method=%s path=%s", method, path)
	}
	data, _ := io.ReadAll(body)
	if !strings.Contains(string(data), `"text":"hello world"`) || !strings.Contains(string(data), `"enter":true`) {
		t.Fatalf("body = %s", data)
	}
}
