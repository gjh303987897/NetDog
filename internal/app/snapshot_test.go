package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/transport/sftp"
)

func TestWriteSnapshots(t *testing.T) {
	dir := filepath.Join("testdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		dark     bool
		open     bool
		section  Section
		sftp     bool
		editor   bool
		keyEdit  bool
		portEdit bool
	}{
		{name: "shell-light.png"},
		{name: "shell-dark.png", dark: true},
		{name: "session-dark.png", dark: true, open: true},
		{name: "settings-light.png", section: SectionSettings},
		{name: "sftp-dark.png", dark: true, sftp: true},
		{name: "ports-dark.png", dark: true, section: SectionPorts},
		{name: "host-editor-light.png", editor: true},
		{name: "key-editor-dark.png", dark: true, section: SectionKeychain, keyEdit: true},
		{name: "port-editor-dark.png", dark: true, section: SectionPorts, portEdit: true},
	} {
		app := New()
		app.Dark = tc.dark
		if tc.section != "" {
			app.Section = tc.section
		}
		if tc.sftp {
			app.sftpOpen = true
			app.sftpPath = "/srv/app"
			app.sftpEntries = []sftp.Entry{
				{Name: "config", Path: "/srv/app/config", Dir: true},
				{Name: "logs", Path: "/srv/app/logs", Dir: true},
				{Name: "README.md", Path: "/srv/app/README.md", Size: 1200},
			}
			app.sftpSelected = "/srv/app/README.md"
			app.sftpPreview = "# Deploy notes\n\nRestart the service after editing.\n"
		}
		if tc.editor {
			app.BeginNewHost()
			app.hostDraft.Label = "Edge Gateway"
			app.hostDraft.Hostname = "edge-01.example.net"
			app.hostDraft.Username = "ops"
			app.hostDraft.Group = "Production"
		}
		if tc.keyEdit {
			app.BeginNewKey()
			app.keyDraft.Label = "Deploy key"
			app.keyDraft.PublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI..."
		}
		if tc.portEdit {
			app.BeginNewPortForward()
			app.portDraft.Label = "Database"
		}
		if tc.open {
			app.OpenLocalTerminal()
			defer app.CloseAll()
		}
		tt := ui.NewTesterWith(app.View, 1180, 760, ui.TesterOptions{Dark: tc.dark})
		tt.Frame()
		tt.Frame()
		file, err := os.Create(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, tt.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
