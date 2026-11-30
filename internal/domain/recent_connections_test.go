package domain

import (
	"slices"
	"strconv"
	"testing"
)

func TestRecentConnectionsOrderAndLimit(t *testing.T) {
	host := ConnectionRef{Kind: HostConnection, ID: "same"}
	db := ConnectionRef{Kind: DatabaseConnectionKind, ID: host.ID}
	pve := ConnectionRef{Kind: ProxmoxConnectionKind, ID: host.ID}
	var history RecentConnections
	for i := range RecentConnectionLimit {
		history = history.Remember(ConnectionRef{Kind: HostConnection, ID: strconv.Itoa(i)})
	}
	before := slices.Clone(history)
	updated := history.Remember(host).Remember(db).Remember(pve).Remember(host)
	want := RecentConnections{host, pve, db, before[0], before[1]}
	if !slices.Equal(updated, want) {
		t.Fatalf("history = %v, want %v", updated, want)
	}
	if !slices.Equal(history, before) {
		t.Fatal("recording a connection changed an earlier copy of the history")
	}
}
