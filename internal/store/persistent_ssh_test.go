package store

import (
	"reflect"
	"testing"

	"netcatty/internal/domain"
)

func TestPersistentSSHRecordsSurviveWithoutOpenTabs(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	records := []domain.PersistentSSHSession{
		{Name: "netdog-f00dcafe", HostID: "target", RouteKey: "route1", Pane: "%0"},
		{Name: "netdog-abcdef01", HostID: "target", RouteKey: "route1"},
	}
	if err := s.Save(State{PersistentSSH: records}); err != nil {
		t.Fatal(err)
	}
	saved, found, err := s.Load()
	if err != nil || !found || len(saved.OpenTabs) != 0 || !reflect.DeepEqual(saved.PersistentSSH, records) {
		t.Fatalf("saved records = %+v, found = %v, error = %v", saved.PersistentSSH, found, err)
	}
}
