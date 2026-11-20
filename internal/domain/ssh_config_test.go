package domain

import "testing"

func TestMergeSSHConfigDifferentPrefixes(t *testing.T) {
	outer := Host{Label: "outer", Hostname: "outer.example", Username: "ops"}
	hop := Host{Label: "bastion", Hostname: "bastion.example", Username: "ops"}
	dest := Host{Label: "app", Hostname: "app.example", Username: "deploy"}
	existing := []Host{{ID: "manual", Label: "bastion", Hostname: hop.Hostname, Username: "ops", Password: "keep"}}
	entries := []SSHConfigEntry{
		{Route: []SSHConfigHop{{Host: outer}, {Host: hop}, {Host: dest}}},
		{Route: []SSHConfigHop{{Host: hop}}},
		{Issue: "unresolved route", Route: []SSHConfigHop{{Host: Host{Label: "skip"}}}},
	}
	hosts, added := MergeSSHConfig(existing, entries)
	if len(hosts) != 4 || added != 3 || hosts[0].Password != "keep" || hosts[0].JumpHostID != "" {
		t.Fatalf("invalid merge: %d additions among %d saved hosts", added, len(hosts))
	}
	route, err := SSHRoute(hosts[3], hosts)
	if err != nil || len(route) != 3 || route[0].Label != "outer" ||
		route[1].Label != "bastion" || route[1].ID == existing[0].ID || route[2].Label != "app" {
		t.Fatalf("invalid imported route of length %d: %v", len(route), err)
	}
	if _, added := MergeSSHConfig(hosts, entries); added != 0 {
		t.Fatalf("re-import added %d records", added)
	}
}
