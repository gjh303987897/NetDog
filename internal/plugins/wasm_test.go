package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetratelabs/wabin/binary"
	"github.com/tetratelabs/wabin/leb128"
	"github.com/tetratelabs/wabin/wasm"

	"netdog/internal/domain"
	"netdog/internal/store"
)

// fixtureModule uses the actual Extism guest imports. It either returns JSON,
// forwards a request to the real host function, or deliberately never returns.
func fixtureModule(payload string, host, infinite bool) *wasm.Module {
	m := &wasm.Module{
		TypeSection: []*wasm.FunctionType{
			{Params: []wasm.ValueType{wasm.ValueTypeI64}, Results: []wasm.ValueType{wasm.ValueTypeI64}},
			{Params: []wasm.ValueType{wasm.ValueTypeI64, wasm.ValueTypeI32}},
			{Params: []wasm.ValueType{wasm.ValueTypeI64, wasm.ValueTypeI64}},
			{Results: []wasm.ValueType{wasm.ValueTypeI32}},
		},
		ImportSection: []*wasm.Import{
			{Module: "extism:host/env", Name: "alloc", Type: wasm.ExternTypeFunc, DescFunc: 0},
			{Module: "extism:host/env", Name: "store_u8", Type: wasm.ExternTypeFunc, DescFunc: 1},
			{Module: "extism:host/env", Name: "output_set", Type: wasm.ExternTypeFunc, DescFunc: 2},
			{Module: "extism:host/user", Name: "netdog_host", Type: wasm.ExternTypeFunc, DescFunc: 0},
			{Module: "extism:host/env", Name: "length", Type: wasm.ExternTypeFunc, DescFunc: 0},
		},
		FunctionSection: []wasm.Index{3},
		ExportSection:   []*wasm.Export{{Type: wasm.ExternTypeFunc, Name: "netdog_call", Index: 5}},
	}
	var body []byte
	i64 := func(n int64) { body = append(body, wasm.OpcodeI64Const); body = append(body, leb128.EncodeInt64(n)...) }
	i32 := func(n int32) { body = append(body, wasm.OpcodeI32Const); body = append(body, leb128.EncodeInt32(n)...) }
	if infinite {
		body = []byte{wasm.OpcodeLoop, 0x40, wasm.OpcodeBr, 0, wasm.OpcodeEnd}
	} else {
		i64(int64(len(payload)))
		body = append(body, wasm.OpcodeCall, 0, wasm.OpcodeLocalSet, 0)
		for i, b := range []byte(payload) {
			body = append(body, wasm.OpcodeLocalGet, 0)
			i64(int64(i))
			body = append(body, wasm.OpcodeI64Add)
			i32(int32(b))
			body = append(body, wasm.OpcodeCall, 1)
		}
		if host {
			body = append(body, wasm.OpcodeLocalGet, 0, wasm.OpcodeCall, 3, wasm.OpcodeLocalSet, 0,
				wasm.OpcodeLocalGet, 0, wasm.OpcodeLocalGet, 0, wasm.OpcodeCall, 4)
		} else {
			body = append(body, wasm.OpcodeLocalGet, 0)
			i64(int64(len(payload)))
		}
		body = append(body, wasm.OpcodeCall, 2)
	}
	i32(0)
	body = append(body, wasm.OpcodeEnd)
	m.CodeSection = []*wasm.Code{{LocalTypes: []wasm.ValueType{wasm.ValueTypeI64}, Body: body}}
	return m
}

func manifestFor(code []byte) domain.Plugin {
	hash := sha256.Sum256(code)
	return domain.Plugin{ID: "org.example.test", Name: "Test WASM", Runtime: "wasm",
		APIVersion: 1, Entrypoint: "plugin.wasm", SHA256: hex.EncodeToString(hash[:]), Permissions: []string{"ui"}}
}

func TestLegacyWASMPluginCanCallNetDogHost(t *testing.T) {
	module := fixtureModule(`{"apiVersion":1,"method":"app.info"}`, true, false)
	module.ImportSection[3].Name = "netcatty_host"
	module.ExportSection[0].Name = "netcatty_call"
	code := binary.EncodeModule(module)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	runtime, err := newWASMBytes(ctx, manifestFor(code), code, t.TempDir(), nil, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.close()
	result, err := runtime.call(ctx, "app.info", nil)
	if err != nil || !strings.Contains(string(result), `"name":"NetDog"`) {
		t.Fatalf("legacy WASM call returned %s: %v", result, err)
	}
}

func writePackage(t *testing.T, p domain.Plugin, code []byte, extra map[string][]byte) string {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"plugin.json": raw, p.Entrypoint: code}
	for name, data := range extra {
		files[name] = data
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "test.netdog-plugin")
	if err := os.WriteFile(filename, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func installAndStart(t *testing.T, m *Manager, code []byte, permissions []string) domain.Plugin {
	t.Helper()
	p := manifestFor(code)
	p.Permissions = permissions
	if _, err := m.Install(writePackage(t, p, code, nil)); err != nil {
		t.Fatal(err)
	}
	if err := m.SetGrants(p.ID, permissions); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWASMPermissionsLifecycleAndRestart(t *testing.T) {
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	code := binary.EncodeModule(fixtureModule(`{"result":{"type":"text","text":"Hello WASM"}}`, false, false))
	p := manifestFor(code)
	p.Enabled = true // Untrusted manifests cannot enable themselves.
	pack := writePackage(t, p, code, nil)
	if _, err := m.Install(pack); err != nil {
		t.Fatal(err)
	}
	if m.List()[0].Enabled {
		t.Fatal("download enabled itself")
	}
	if err := m.Start(p.ID); err == nil {
		t.Fatal("disabled plugin started")
	}
	if err := m.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(p.ID); err == nil {
		t.Fatal("missing approval accepted")
	}
	if err := m.SetGrants(p.ID, []string{"shell"}); err == nil {
		t.Fatal("undeclared grant accepted")
	}
	if err := m.SetGrants(p.ID, []string{"ui"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	out, err := m.Call(p.ID, "view.get", nil, time.Second)
	if err != nil || !strings.Contains(string(out), "Hello WASM") {
		t.Fatalf("view=%s err=%v", out, err)
	}
	// Concurrent callers share one Extism instance without data races.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Call(p.ID, "view.get", nil, time.Second); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if err := m.SetGrants(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if m.State(p.ID) != "stopped" {
		t.Fatal("revocation left plugin running")
	}
	if _, err := m.Call(p.ID, "view.get", nil, time.Second); err == nil {
		t.Fatal("stopped plugin callable")
	}
	if err := m.SetGrants(p.ID, []string{"ui"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.StopAll()
	if !reopened.List()[0].Enabled || len(reopened.Grants(p.ID)) != 1 {
		t.Fatal("approval not persisted")
	}
	if err := reopened.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := reopened.SetEnabled(p.ID, false); err != nil {
		t.Fatal(err)
	}
	if reopened.State(p.ID) != "stopped" {
		t.Fatal("disable left plugin running")
	}
}

func TestWASMTimeoutAndStopInterruptExecution(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "stop"}[stop], func(t *testing.T) {
			m, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer m.StopAll()
			code := binary.EncodeModule(fixtureModule("", false, true))
			p := installAndStart(t, m, code, []string{"ui"})
			timeout := 50 * time.Millisecond
			if stop {
				timeout = 3 * time.Second
			}
			done := make(chan error, 1)
			go func() { _, err := m.Call(p.ID, "view.get", nil, timeout); done <- err }()
			if stop {
				m.mu.Lock()
				engine := m.running[p.ID].engine
				m.mu.Unlock()
				deadline := time.Now().Add(time.Second)
				for len(engine.gate) == 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if len(engine.gate) == 0 {
					t.Fatal("guest execution did not start")
				}
				m.Stop(p.ID)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("infinite execution succeeded")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("execution did not terminate")
			}
			if m.State(p.ID) == "running" {
				t.Fatal("terminated module marked running")
			}
		})
	}
}

func TestWASMHostPermissionAndIsolation(t *testing.T) {
	for _, grant := range []bool{false, true} {
		t.Run(map[bool]string{false: "denied", true: "allowed"}[grant], func(t *testing.T) {
			root := t.TempDir()
			m, err := Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer m.StopAll()
			code := binary.EncodeModule(fixtureModule(`{"apiVersion":1,"method":"storage.set","params":{"key":"answer","value":42}}`, true, false))
			permissions := []string{"ui"}
			if grant {
				permissions = append(permissions, "storage")
			}
			p := installAndStart(t, m, code, permissions)
			out, err := m.Call(p.ID, "view.get", nil, time.Second)
			if grant {
				if err != nil || string(out) != "true" {
					t.Fatalf("host result=%s err=%v", out, err)
				}
				data, err := store.LoadPluginData(root, p.ID)
				if err != nil || string(data["answer"]) != "42" {
					t.Fatalf("data=%v err=%v", data, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Fatalf("host call bypassed permission: %s %v", out, err)
			}
			other, err := store.LoadPluginData(root, "other")
			if err != nil || len(other) != 0 {
				t.Fatal("storage isolation failed")
			}
		})
	}
}

func TestStopAllCancelsStartup(t *testing.T) {
	module := fixtureModule(`{"result":true}`, false, false)
	module.TypeSection = append(module.TypeSection, &wasm.FunctionType{})
	module.FunctionSection = append(module.FunctionSection, 4)
	module.CodeSection = append(module.CodeSection, &wasm.Code{
		Body: []byte{wasm.OpcodeLoop, 0x40, wasm.OpcodeBr, 0, wasm.OpcodeEnd, wasm.OpcodeEnd},
	})
	start := wasm.Index(6)
	module.StartSection = &start
	code := binary.EncodeModule(module)
	p := manifestFor(code)
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	if _, err := m.Install(writePackage(t, p, code, nil)); err != nil {
		t.Fatal(err)
	}
	if err := m.SetGrants(p.ID, p.Permissions); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.Start(p.ID) }()
	deadline := time.Now().Add(time.Second)
	for m.State(p.ID) != "starting" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if m.State(p.ID) != "starting" {
		t.Fatal("startup not observed")
	}
	stopped := make(chan struct{})
	go func() { m.StopAll(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("StopAll waited for the startup timeout")
	}
	if err := <-done; err == nil {
		t.Fatal("cancelled startup succeeded")
	}
	if m.State(p.ID) != "stopped" {
		t.Fatal("cancelled startup not stopped")
	}
}

func TestWASMMemoryAndImportsRestricted(t *testing.T) {
	for _, kind := range []string{"memory", "unknown-import", "export", "checksum"} {
		t.Run(kind, func(t *testing.T) {
			m, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer m.StopAll()
			module := fixtureModule(`{"result":true}`, false, false)
			switch kind {
			case "memory":
				module.MemorySection = &wasm.Memory{Min: 1025}
			case "unknown-import":
				module.ImportSection[0].Module = "native.shell"
			case "export":
				module.ExportSection = nil
			}
			code := binary.EncodeModule(module)
			p := manifestFor(code)
			if _, err := m.Install(writePackage(t, p, code, nil)); err != nil {
				t.Fatal(err)
			}
			if kind == "checksum" {
				if err := os.WriteFile(filepath.Join(m.root, p.ID, p.Entrypoint), []byte("tampered"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_ = m.SetGrants(p.ID, p.Permissions)
			_ = m.SetEnabled(p.ID, true)
			if err := m.Start(p.ID); err == nil {
				t.Fatal("invalid or unsafe module started")
			}
			if m.State(p.ID) != "error" {
				t.Fatal("failed startup not reflected in state")
			}
		})
	}
}

func TestWASMExtismHTTPDenied(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("should never be requested"))
	}))
	defer server.Close()
	raw, _ := json.Marshal(map[string]string{"url": server.URL})
	module := fixtureModule(string(raw), true, false)
	module.TypeSection = append(module.TypeSection, &wasm.FunctionType{
		Params: []wasm.ValueType{wasm.ValueTypeI64, wasm.ValueTypeI64}, Results: []wasm.ValueType{wasm.ValueTypeI64},
	})
	module.ImportSection[3] = &wasm.Import{Module: "extism:host/env", Name: "http_request", Type: wasm.ExternTypeFunc, DescFunc: 4}
	// http_request takes request and body pointers; this request has no body.
	module.CodeSection[0].Body = bytes.Replace(module.CodeSection[0].Body,
		[]byte{wasm.OpcodeCall, 3}, []byte{wasm.OpcodeI64Const, 0, wasm.OpcodeCall, 3}, 1)
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	p := installAndStart(t, m, binary.EncodeModule(module), nil)
	_, err = m.Call(p.ID, "probe", nil, time.Second)
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("HTTP should be denied by runtime: %v", err)
	}
	if requests.Load() != 0 {
		t.Fatal("WASM plugin made an unapproved HTTP request")
	}
}

func TestGoCounterPluginEndToEnd(t *testing.T) {
	// Compile the shipped SDK and example with the same Go toolchain as the app.
	outfile := filepath.Join(t.TempDir(), "counter.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", outfile, "./plugins/examples/counter")
	cmd.Dir = "../.."
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GOOS=") && !strings.HasPrefix(entry, "GOARCH=") &&
			!strings.HasPrefix(entry, "GOFLAGS=") && !strings.HasPrefix(entry, "CGO_ENABLED=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build guest: %v\n%s", err, output)
	}
	code, err := os.ReadFile(outfile)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	p := installAndStart(t, m, code, []string{"ui", "storage"})
	for count := 0; count < 2; count++ {
		view, err := m.Call(p.ID, "view.get", nil, 5*time.Second)
		if err != nil || !bytes.Contains(view, []byte("WASM counter: "+string(rune('0'+count)))) {
			t.Fatalf("counter view=%s err=%v", view, err)
		}
		if _, err := m.Call(p.ID, "view.event", map[string]any{"id": "increment"}, 5*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	m.Stop(p.ID)
	if err := m.Start(p.ID); err != nil {
		t.Fatal(err)
	}
	view, err := m.Call(p.ID, "view.get", nil, 5*time.Second)
	if err != nil || !bytes.Contains(view, []byte("WASM counter: 2")) {
		t.Fatalf("restored view=%s err=%v", view, err)
	}
}

func TestHostAPIMethods(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	for _, method := range []string{"shell.exec", "ssh.credentials", "http.request"} {
		raw, _ := json.Marshal(wasmRequest{APIVersion: 1, Method: method})
		if _, err := hostCall(ctx, root, "test", []string{"storage"}, raw); err == nil {
			t.Fatal("unexpected host capability")
		}
	}
	if _, err := hostCall(ctx, root, "test", nil, []byte(`{"apiVersion":1,"method":"app.info"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := hostCall(ctx, root, "test", []string{"storage"}, []byte(`{"apiVersion":1,"method":"storage.set","params":{"key":"x","value":123}}`)); err != nil {
		t.Fatal(err)
	}
	out, err := hostCall(ctx, root, "test", []string{"storage"}, []byte(`{"apiVersion":1,"method":"storage.get","params":{"key":"x"}}`))
	if err != nil || string(out) != "123" {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := hostCall(ctx, root, "test", []string{"storage"}, []byte(`{"apiVersion":1,"method":"storage.delete","params":{"key":"x"}}`)); err != nil {
		t.Fatal(err)
	}
	out, err = hostCall(ctx, root, "test", []string{"storage"}, []byte(`{"apiVersion":1,"method":"storage.get","params":{"key":"x"}}`))
	if err != nil || string(out) != "null" {
		t.Fatalf("%s %v", out, err)
	}
}
