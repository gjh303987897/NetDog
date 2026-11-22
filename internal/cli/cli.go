package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"netdog/internal/brand"
)

type discovery struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

// Run executes a CLI command against the running app.
func Run(args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		usage()
		return 0
	}
	dir, err := mygo.App.Path(mygo.PathAppData)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	data, err := os.ReadFile(filepath.Join(dir, brand.Name, "bridge.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "NetDog is not running (bridge.json missing)")
		return 1
	}
	var target discovery
	if err := json.Unmarshal(data, &target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	method, path, body := route(args)
	if args[0] == "markdown" {
		body, err = markdownRequest(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		method, path = http.MethodPost, "/terminal/markdown"
	}
	if path == "" {
		usage()
		return 2
	}
	req, err := http.NewRequest(method, "http://"+target.Address+path, body)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	req.Header.Set("Authorization", "Bearer "+target.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	output, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		fmt.Fprintln(os.Stderr, strings.TrimSpace(string(output)))
		return 1
	}
	os.Stdout.Write(output)
	if len(output) > 0 && output[len(output)-1] != '\n' {
		fmt.Println()
	}
	return 0
}

func markdownRequest(args []string) (io.Reader, error) {
	session, file := brand.Env("SESSION"), ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "--session=") {
			session = strings.TrimPrefix(arg, "--session=")
		} else if file == "" {
			file = arg
		} else {
			return nil, fmt.Errorf("usage: netdog cli markdown <file> [--session=<id>]")
		}
	}
	if file == "" {
		return nil, fmt.Errorf("Markdown file path is required")
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 256<<10 {
		return nil, fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (256<<10)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 256<<10 || !utf8.Valid(data) {
		return nil, fmt.Errorf("Markdown must be UTF-8 text up to 256 KiB")
	}
	payload, err := json.Marshal(map[string]string{"session": session, "name": filepath.Base(file), "text": string(data)})
	return bytes.NewReader(payload), err
}

func route(args []string) (method, path string, body io.Reader) {
	switch args[0] {
	case "status":
		return http.MethodGet, "/status", nil
	case "hosts":
		return http.MethodGet, "/hosts", nil
	case "open":
		if len(args) < 2 {
			return "", "", nil
		}
		return http.MethodPost, "/hosts/" + args[1] + "/open", nil
	case "read":
		path := "/terminal/read"
		if len(args) > 1 {
			path += "?session=" + url.QueryEscape(args[1])
		}
		return http.MethodGet, path, nil
	case "send":
		if len(args) < 2 {
			return "", "", nil
		}
		session := ""
		text := ""
		enter := false
		for _, arg := range args[1:] {
			switch {
			case arg == "--enter":
				enter = true
			case strings.HasPrefix(arg, "--session="):
				session = strings.TrimPrefix(arg, "--session=")
			case text == "":
				text = arg
			default:
				text += " " + arg
			}
		}
		payload, _ := json.Marshal(map[string]any{"session": session, "text": text, "enter": enter})
		return http.MethodPost, "/terminal/send", bytes.NewReader(payload)
	case "sftp-list":
		path := "/sftp/list"
		if len(args) > 1 {
			path += "?path=" + url.QueryEscape(args[1])
		}
		return http.MethodGet, path, nil
	case "sftp-read":
		if len(args) < 2 {
			return "", "", nil
		}
		return http.MethodGet, "/sftp/read?path=" + url.QueryEscape(args[1]), nil
	default:
		return "", "", nil
	}
}

func usage() {
	fmt.Print(`Usage: netdog cli <command>

Commands:
  status
  hosts
  open <host-id>
  read [session-id]
  send [--session=<id>] [--enter] <text>
  sftp-list [path]
  sftp-read <remote-path>
  markdown <file> [--session=<id>]
`)
}
