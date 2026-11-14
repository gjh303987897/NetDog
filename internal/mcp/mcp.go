package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type discovery struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

var tools = []map[string]any{
	tool("netcatty_status", "Report bridge and session status.", nil),
	tool("netcatty_hosts", "List saved hosts.", nil),
	tool("netcatty_open", "Open a saved host by ID.", map[string]any{"id": prop("string", "Host ID")}),
	tool("netcatty_terminal_read", "Read active or named terminal output.", map[string]any{"session": prop("string", "Optional session ID")}),
	tool("netcatty_terminal_send", "Send terminal input.", map[string]any{"text": prop("string", "Text to send"), "session": prop("string", "Optional session ID"), "enter": prop("boolean", "Press Enter")}),
	tool("netcatty_sftp_list", "List an SFTP directory.", map[string]any{"path": prop("string", "Remote path")}),
	tool("netcatty_sftp_read", "Read an SFTP file.", map[string]any{"path": prop("string", "Remote path")}),
}

// Run serves MCP over stdin/stdout.
func Run() int {
	target, err := loadTarget()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		if req.ID == nil {
			continue
		}
		result, err := handle(target, req)
		reply := response{JSONRPC: "2.0", ID: req.ID, Result: result}
		if err != nil {
			reply.Result = nil
			reply.Error = &rpcError{Code: -32000, Message: err.Error()}
		}
		if err := encoder.Encode(reply); err != nil {
			return 1
		}
	}
	return 0
}

func handle(target discovery, req request) (any, error) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "netcatty", "version": "0.0.0"},
		}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			return nil, err
		}
		text, err := callTool(target, call.Name, call.Arguments)
		if err != nil {
			return nil, err
		}
		return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}, nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

func callTool(target discovery, name string, args map[string]any) (string, error) {
	method, path, body := http.MethodGet, "", io.Reader(nil)
	switch name {
	case "netcatty_status":
		path = "/status"
	case "netcatty_hosts":
		path = "/hosts"
	case "netcatty_open":
		path = "/hosts/" + stringArg(args, "id") + "/open"
		method = http.MethodPost
	case "netcatty_terminal_read":
		path = "/terminal/read?session=" + stringArg(args, "session")
	case "netcatty_terminal_send":
		path = "/terminal/send"
		method = http.MethodPost
		payload, _ := json.Marshal(map[string]any{"session": stringArg(args, "session"), "text": stringArg(args, "text"), "enter": boolArg(args, "enter")})
		body = bytes.NewReader(payload)
	case "netcatty_sftp_list":
		path = "/sftp/list?path=" + stringArg(args, "path")
	case "netcatty_sftp_read":
		path = "/sftp/read?path=" + stringArg(args, "path")
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	req, err := http.NewRequest(method, "http://"+target.Address+path, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+target.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s", bytes.TrimSpace(data))
	}
	return string(data), nil
}

func loadTarget() (discovery, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return discovery{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "bridge.json"))
	if err != nil {
		return discovery{}, fmt.Errorf("Netcatty is not running")
	}
	var target discovery
	return target, json.Unmarshal(data, &target)
}

func tool(name, description string, properties map[string]any) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	return map[string]any{
		"name": name, "description": description,
		"inputSchema": map[string]any{"type": "object", "properties": properties},
	}
}

func prop(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func boolArg(args map[string]any, key string) bool {
	value, _ := args[key].(bool)
	return value
}
