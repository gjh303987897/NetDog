package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero"

	"netdog/internal/domain"
	"netdog/internal/store"
)

type wasmRuntime struct {
	plugin   *extism.Plugin
	compiled *extism.CompiledPlugin
	entry    string
	gate     chan struct{}
	once     sync.Once
}

type wasmRequest struct {
	APIVersion int            `json:"apiVersion"`
	Method     string         `json:"method"`
	Params     map[string]any `json:"params,omitempty"`
}

type wasmResponse struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func newWASM(ctx context.Context, manifest domain.Plugin, dir, root string, grants []string, log func(string)) (*wasmRuntime, error) {
	code, err := readPrivateFile(dir, manifest.Entrypoint, maxWASMBytes)
	if err != nil {
		return nil, err
	}
	return newWASMBytes(ctx, manifest, code, root, grants, log)
}

// Embedded defaults and installed packages share the same verification,
// interpreter, capability checks, memory bounds and execution deadlines.
func newWASMBytes(ctx context.Context, manifest domain.Plugin, code []byte, root string, grants []string, log func(string)) (*wasmRuntime, error) {
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	if err := verifyWASM(manifest, code); err != nil {
		return nil, err
	}
	callHost := func(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
		length, err := p.LengthWithContext(ctx, stack[0])
		if err != nil || length > maxMessageBytes {
			panic("invalid host request size")
		}
		raw, err := p.ReadBytes(stack[0])
		if err != nil {
			panic("invalid host request")
		}
		result, err := hostCall(ctx, root, manifest.ID, grants, raw)
		reply := wasmResponse{Result: result}
		if err != nil {
			reply.Error = err.Error()
		}
		data, err := json.Marshal(reply)
		if err != nil {
			panic("encode host response")
		}
		if len(data) > maxMessageBytes {
			data = []byte(`{"error":"host response exceeds 1 MiB"}`)
		}
		stack[0], err = p.WriteBytes(data)
		if err != nil {
			panic("write host response")
		}
	}
	pointer := []extism.ValueType{extism.ValueTypePTR}
	hosts := []extism.HostFunction{
		extism.NewHostFunctionWithStack("netdog_host", callHost, pointer, pointer),
		extism.NewHostFunctionWithStack("netcatty_host", callHost, pointer, pointer),
	}

	// Interpreter mode does not generate executable memory. There are no
	// inherited environment variables, preopened directories or network grants.
	compiled, err := extism.NewCompiledPlugin(ctx, extism.Manifest{
		Wasm:    []extism.Wasm{extism.WasmData{Data: code}},
		Memory:  &extism.ManifestMemory{MaxPages: 1024, MaxVarBytes: 1 << 20, MaxHttpResponseBytes: 0},
		Timeout: uint64(maxCallDuration.Milliseconds()),
	}, extism.PluginConfig{
		RuntimeConfig: wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(1024).WithCloseOnContextDone(true),
		EnableWasi:    true,
	}, hosts)
	if err != nil {
		return nil, fmt.Errorf("compile WASM plugin: %w", err)
	}
	p, err := compiled.Instance(ctx, extism.PluginInstanceConfig{ModuleConfig: wazero.NewModuleConfig()})
	if err != nil {
		_ = compiled.Close(context.Background())
		return nil, fmt.Errorf("initialize WASM plugin: %w", err)
	}
	entry := "netdog_call"
	if !p.FunctionExists(entry) {
		entry = "netcatty_call"
		if !p.FunctionExists(entry) {
			_ = p.Close(context.Background())
			_ = compiled.Close(context.Background())
			return nil, fmt.Errorf("WASM plugin must export netdog_call")
		}
	}
	p.SetLogger(func(level extism.LogLevel, message string) { log(level.String() + ": " + message) })
	return &wasmRuntime{plugin: p, compiled: compiled, entry: entry, gate: make(chan struct{}, 1)}, nil
}

func (r *wasmRuntime) close() {
	r.once.Do(func() {
		r.gate <- struct{}{}
		defer func() { <-r.gate }()
		_ = r.plugin.Close(context.Background())
		_ = r.compiled.Close(context.Background())
	})
}

func (r *wasmRuntime) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	data, err := json.Marshal(wasmRequest{APIVersion: domain.PluginAPIVersion, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if len(data) > maxMessageBytes {
		return nil, fmt.Errorf("plugin request exceeds 1 MiB")
	}
	select {
	case r.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-r.gate }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	exit, out, err := r.plugin.CallWithContext(ctx, r.entry, data)
	if err != nil {
		return nil, &runtimeError{fmt.Errorf("WASM execution failed: %w", err)}
	}
	if exit != 0 {
		return nil, fmt.Errorf("plugin returned exit code %d", exit)
	}
	if len(out) > maxMessageBytes {
		return nil, &runtimeError{fmt.Errorf("plugin response exceeds 1 MiB")}
	}
	var reply wasmResponse
	if err := json.Unmarshal(out, &reply); err != nil {
		return nil, fmt.Errorf("invalid plugin JSON response: %w", err)
	}
	if reply.Error != "" {
		return nil, fmt.Errorf("plugin: %s", reply.Error)
	}
	if len(reply.Result) == 0 {
		return nil, fmt.Errorf("plugin response needs result or error")
	}
	return reply.Result, nil
}

// Storage operations use a shared lock across plugin instances, including an
// instance being stopped and its replacement. No plugin can choose another ID.
var pluginDataMu sync.Mutex

func hostCall(ctx context.Context, root, id string, grants []string, raw []byte) (json.RawMessage, error) {
	var req struct {
		APIVersion int    `json:"apiVersion"`
		Method     string `json:"method"`
		Params     struct {
			Key   string          `json:"key"`
			Value json.RawMessage `json:"value"`
		} `json:"params"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("invalid host request")
	}
	if req.APIVersion != domain.PluginAPIVersion {
		return nil, fmt.Errorf("unsupported host API version")
	}
	if req.Method == "app.info" {
		return json.Marshal(map[string]any{"name": "NetDog", "pluginId": id, "apiVersion": domain.PluginAPIVersion,
			"capabilities": []string{"ui", "storage"}})
	}
	if req.Method != "storage.get" && req.Method != "storage.set" && req.Method != "storage.delete" {
		return nil, fmt.Errorf("unsupported host method %q", req.Method)
	}
	if !slices.Contains(grants, domain.PluginPermissionKV) {
		return nil, fmt.Errorf("storage permission denied")
	}
	if req.Params.Key == "" || len(req.Params.Key) > 128 {
		return nil, fmt.Errorf("storage key must contain 1 to 128 bytes")
	}
	pluginDataMu.Lock()
	defer pluginDataMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := store.LoadPluginData(root, id)
	if err != nil {
		return nil, err
	}
	switch req.Method {
	case "storage.get":
		if value, ok := data[req.Params.Key]; ok {
			return value, nil
		}
		return json.RawMessage("null"), nil
	case "storage.set":
		if !json.Valid(req.Params.Value) {
			return nil, fmt.Errorf("storage value must be JSON")
		}
		data[req.Params.Key] = req.Params.Value
	case "storage.delete":
		delete(data, req.Params.Key)
	}
	if err := store.SavePluginData(root, id, data); err != nil {
		return nil, err
	}
	return json.RawMessage("true"), nil
}
