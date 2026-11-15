package domain

import "reflect"

// IsLegacyDemoHost matches the entire original record, including credentials
// and optional fields. Matching only its ID or label would delete user edits.
// These predicates exist solely to migrate vaults created by the old shell;
// they must never be used to seed a new vault.
func IsLegacyDemoHost(host Host) bool {
	var original Host
	switch host.ID {
	case "edge-1":
		original = Host{ID: "edge-1", Label: "Edge Gateway", Hostname: "edge-01.example.net", Username: "ops", Group: "Production", Protocol: ProtocolSSH}
	case "build-1":
		original = Host{ID: "build-1", Label: "Build Runner", Hostname: "build-02.example.net", Username: "deploy", Group: "Production", Protocol: ProtocolSSH}
	case "db-1":
		original = Host{ID: "db-1", Label: "Primary Database", Hostname: "db-01.example.net", Username: "dba", Group: "Production", Protocol: ProtocolSSH}
	case "lab-1":
		original = Host{ID: "lab-1", Label: "Home Lab", Hostname: "192.168.1.20", Username: "admin", Group: "Lab", Protocol: ProtocolSSH}
	case "local":
		original = Host{ID: "local", Label: "Local Terminal", Hostname: "localhost", Username: "local", Group: "Local", Protocol: ProtocolLocal}
	default:
		return false
	}
	return reflect.DeepEqual(host, NormalizeHost(original))
}

func IsLegacyDemoKey(key SSHKey) bool {
	return key == (SSHKey{ID: "key-deploy", Label: "Deploy key", PublicKey: "ssh-ed25519 ... deploy@netcatty"})
}

func IsLegacyDemoSnippet(snippet Snippet) bool {
	return reflect.DeepEqual(snippet, Snippet{ID: "snippet-uptime", Label: "Check uptime", Command: "uptime"}) ||
		reflect.DeepEqual(snippet, Snippet{ID: "snippet-disk", Label: "Disk usage", Command: "df -h"})
}

func IsLegacyDemoKnownHost(host KnownHost) bool {
	return host == (KnownHost{ID: "known-edge", Hostname: "edge-01.example.net", Port: 22, KeyType: "ssh-ed25519"})
}

func IsLegacyDemoForward(forward PortForward) bool {
	return forward == (PortForward{ID: "port-db", Label: "Database", HostID: "db-1", LocalPort: 5432, RemoteHost: "127.0.0.1", RemotePort: 5432})
}
