package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestBridgeAuthAndHosts(t *testing.T) {
	app := newTestApp()
	dir := t.TempDir()
	if err := app.StartBridge(dir); err != nil {
		t.Fatal(err)
	}
	defer app.StopBridge()
	data, err := os.ReadFile(filepath.Join(dir, "bridge.json"))
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		Address string `json:"address"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(data, &target); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, "http://"+target.Address+"/hosts", nil)
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	request, _ = http.NewRequest(http.MethodGet, "http://"+target.Address+"/hosts", nil)
	request.Header.Set("Authorization", "Bearer "+target.Token)
	resp, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var hosts []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&hosts); err != nil || len(hosts) == 0 {
		t.Fatalf("hosts=%v err=%v", hosts, err)
	}
}
