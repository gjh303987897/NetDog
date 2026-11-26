package store

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"netdog/internal/domain"
)

func TestProxmoxConnectionsStayEncryptedAndDeviceLocal(t *testing.T) {
	dir := t.TempDir()
	key := [32]byte{1, 2, 3}
	s, err := OpenWithKey(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	state := State{Hosts: []domain.Host{{ID: "ssh-host", Hostname: "pve.internal"}}}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	configs := []domain.ProxmoxConnection{{
		ID: "cluster", Name: "Lab", Endpoint: "https://pve.internal:8006",
		TokenID: "operator@pve!netdog", TokenSecret: "example-regression-test-token",
		CA: "test PEM content", JumpHostID: "jump", NodeHostID: "ssh-host",
		NodeHosts:  map[string]string{"pve-a": "", "pve-b": "second-node"},
		GuestHosts: map[string]string{"qemu/100": "vm-ssh", "lxc/101": "container-ssh"},
	}}
	if err := s.SaveProxmoxConnections(configs); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(s.Path())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("saving Proxmox connections changed the exported vault state")
	}
	encrypted, err := os.ReadFile(filepath.Join(dir, proxmoxConnectionsFile))
	if err != nil || !bytes.HasPrefix(encrypted, []byte(encryptedPrefix)) ||
		bytes.Contains(encrypted, []byte(configs[0].TokenSecret)) {
		t.Fatal("Proxmox connection file is not encrypted")
	}
	reopened, err := OpenWithKey(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.LoadProxmoxConnections(); err != nil || !reflect.DeepEqual(got, configs) {
		t.Fatalf("could not reload Proxmox connections and guest links: %v", err)
	}
	wrongKey, err := OpenWithKey(dir, [32]byte{2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongKey.LoadProxmoxConnections(); err == nil {
		t.Fatal("Proxmox connections could be read with a different vault key")
	}
}
