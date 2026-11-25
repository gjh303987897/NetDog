package store

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"netdog/internal/domain"
)

func TestRemoteDesktopProfilesUseVaultEncryption(t *testing.T) {
	vault, err := OpenWithKey(t.TempDir(), [32]byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	hosts := []domain.Host{
		{ID: "one", Protocol: domain.ProtocolVNC, Hostname: "desktop", JumpHostID: "bastion", Password: "unique test VNC credential"},
		{ID: "two", Protocol: domain.ProtocolRDP, Hostname: "windows", Username: "alice", RDPDomain: "DOMAIN", RDPCertificate: strings.Repeat("ab", 32), Password: "unique test RDP credential"},
	}
	if err := vault.Save(State{Hosts: hosts, OpenTabs: []domain.Session{{ID: "tab", HostID: "one", Desktop: domain.ProtocolVNC}}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(vault.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range hosts {
		if bytes.Contains(raw, []byte(host.Password)) {
			t.Fatal("remote desktop password was written in clear text")
		}
	}
	loaded, found, err := vault.Load()
	if err != nil || !found || len(loaded.Hosts) != 2 || len(loaded.OpenTabs) != 1 {
		t.Fatalf("load saved profiles: %t, %v", found, err)
	}
	if loaded.Hosts[0].Password != hosts[0].Password || loaded.Hosts[0].JumpHostID != "bastion" || loaded.OpenTabs[0].Desktop != domain.ProtocolVNC ||
		loaded.Hosts[1].RDPCertificate != hosts[1].RDPCertificate || loaded.Hosts[1].RDPDomain != "DOMAIN" || loaded.Hosts[1].Password != hosts[1].Password {
		t.Fatal("could not restore remote desktop profiles and tabs")
	}
}
