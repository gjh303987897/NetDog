package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMarkdownRequestReadsInvokingDirectoryAndSession(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("NETCATTY_SESSION", "current-session")
	text := "# 中文标题\n\n**Native** Markdown\n"
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args    []string
		session string
	}{
		{[]string{"README.md"}, "current-session"},
		{[]string{"README.md", "--session=other"}, "other"},
	} {
		body, err := markdownRequest(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]string
		if err := json.NewDecoder(body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["session"] != tc.session || payload["text"] != text || payload["name"] != "README.md" {
			t.Fatalf("payload=%v", payload)
		}
	}
}

func TestMarkdownRequestRejectsInvalidFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "invalid.md")
	for _, data := range [][]byte{{0xff}, bytes.Repeat([]byte("x"), (256<<10)+1)} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := markdownRequest([]string{file}); err == nil {
			t.Fatal("invalid document accepted")
		}
	}
	for _, args := range [][]string{nil, {t.TempDir()}, {file + "-missing"}, {file, "extra"}} {
		if _, err := markdownRequest(args); err == nil {
			t.Fatalf("invalid request accepted: %v", args)
		}
	}
}
