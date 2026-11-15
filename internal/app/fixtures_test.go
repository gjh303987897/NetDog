package app

import "netcatty/internal/domain"

// newTestApp supplies sample data only to tests that exercise populated vaults.
// Production and first-launch tests always use New directly.
func newTestApp() *App {
	app := New()
	app.Hosts = []domain.Host{
		domain.NormalizeHost(domain.Host{ID: "edge-1", Label: "Edge Gateway", Hostname: "edge-01.example.net", Username: "ops", Group: "Production", Protocol: domain.ProtocolSSH}),
		domain.NormalizeHost(domain.Host{ID: "build-1", Label: "Build Runner", Hostname: "build-02.example.net", Username: "deploy", Group: "Production", Protocol: domain.ProtocolSSH}),
		domain.NormalizeHost(domain.Host{ID: "db-1", Label: "Primary Database", Hostname: "db-01.example.net", Username: "dba", Group: "Production", Protocol: domain.ProtocolSSH}),
		domain.NormalizeHost(domain.Host{ID: "lab-1", Label: "Home Lab", Hostname: "192.168.1.20", Username: "admin", Group: "Lab", Protocol: domain.ProtocolSSH}),
		domain.NormalizeHost(domain.Host{ID: "local", Label: "Local Terminal", Hostname: "localhost", Username: "local", Group: "Local", Protocol: domain.ProtocolLocal}),
	}
	app.Keys = []domain.SSHKey{{ID: "key-deploy", Label: "Deploy key", PublicKey: "ssh-ed25519 ... deploy@netcatty"}}
	app.Snippets = []domain.Snippet{
		{ID: "snippet-uptime", Label: "Check uptime", Command: "uptime"},
		{ID: "snippet-disk", Label: "Disk usage", Command: "df -h"},
	}
	app.Known = []domain.KnownHost{{ID: "known-edge", Hostname: "edge-01.example.net", Port: 22, KeyType: "ssh-ed25519"}}
	app.Ports = []domain.PortForward{{ID: "port-db", Label: "Database", HostID: "db-1", LocalPort: 5432, RemoteHost: "127.0.0.1", RemotePort: 5432}}
	return app
}
