package domain

import (
	"reflect"
	"testing"
)

// Changing any stored field must prevent deletion. This also covers credentials,
// references and optional fields that the current UI does not expose.
func assertDemoEditsPreserved[T any](t *testing.T, original T, matches func(T) bool) {
	t.Helper()
	if !matches(original) {
		t.Fatalf("original seed not recognized: %+v", original)
	}
	value := reflect.ValueOf(original)
	for i := range value.NumField() {
		if value.Type().Field(i).Tag.Get("json") == "-" {
			continue
		}
		edited := reflect.New(value.Type()).Elem()
		edited.Set(value)
		field := edited.Field(i)
		switch field.Kind() {
		case reflect.String:
			field.SetString(field.String() + "-edited")
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.Bool:
			field.SetBool(!field.Bool())
		case reflect.Slice:
			field.Set(reflect.ValueOf([]string{"user-tag"}))
		default:
			t.Fatalf("add edit coverage for %s", value.Type().Field(i).Name)
		}
		if matches(edited.Interface().(T)) {
			t.Errorf("edited %s was recognized as a demo", value.Type().Field(i).Name)
		}
	}
}

func TestLegacyDemoMatchesOnlyUnmodifiedRecords(t *testing.T) {
	for _, host := range []Host{
		{ID: "edge-1", Label: "Edge Gateway", Hostname: "edge-01.example.net", Username: "ops", Group: "Production", Protocol: ProtocolSSH},
		{ID: "build-1", Label: "Build Runner", Hostname: "build-02.example.net", Username: "deploy", Group: "Production", Protocol: ProtocolSSH},
		{ID: "db-1", Label: "Primary Database", Hostname: "db-01.example.net", Username: "dba", Group: "Production", Protocol: ProtocolSSH},
		{ID: "lab-1", Label: "Home Lab", Hostname: "192.168.1.20", Username: "admin", Group: "Lab", Protocol: ProtocolSSH},
		{ID: "local", Label: "Local Terminal", Hostname: "localhost", Username: "local", Group: "Local", Protocol: ProtocolLocal},
	} {
		t.Run(host.ID, func(t *testing.T) {
			assertDemoEditsPreserved(t, NormalizeHost(host), IsLegacyDemoHost)
		})
	}
	assertDemoEditsPreserved(t, SSHKey{ID: "key-deploy", Label: "Deploy key", PublicKey: "ssh-ed25519 ... deploy@netcatty"}, IsLegacyDemoKey)
	for _, snippet := range []Snippet{
		{ID: "snippet-uptime", Label: "Check uptime", Command: "uptime"},
		{ID: "snippet-disk", Label: "Disk usage", Command: "df -h"},
	} {
		assertDemoEditsPreserved(t, snippet, IsLegacyDemoSnippet)
	}
	assertDemoEditsPreserved(t, KnownHost{ID: "known-edge", Hostname: "edge-01.example.net", Port: 22, KeyType: "ssh-ed25519"}, IsLegacyDemoKnownHost)
	assertDemoEditsPreserved(t, PortForward{ID: "port-db", Label: "Database", HostID: "db-1", LocalPort: 5432, RemoteHost: "127.0.0.1", RemotePort: 5432}, IsLegacyDemoForward)
}
