package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func TestStorageWorkspaceSavesAndRemovesConnections(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1000, 760)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Storage")
	click("Add WebDAV")
	typeField := func(label, value string) {
		t.Helper()
		rect, found := tt.Find(label)
		if !found {
			t.Fatalf("missing field %q", label)
		}
		// The field label is drawn above its 44-point input.
		tt.ClickAt(rect.X+16, rect.Y+rect.H+16)
		tt.Type(value)
	}
	typeField("Name", "Team files")
	typeField("WebDAV URL", "https://example.net/dav/")
	click("Save")
	tt.Frame()
	connections, err := s.LoadStorageConnections()
	if err != nil || len(connections) != 1 || connections[0].Endpoint != "https://example.net/dav/" || !tt.HasText("Team files") {
		t.Fatalf("saving the WebDAV profile failed: %v %s", err, a.storage.formError)
	}
	click("Delete")
	click("Confirm deletion")
	tt.Frame()
	if tt.HasText("Team files") {
		t.Fatal("deleted connection remains in the workspace")
	}
	click("Add S3")
	tt.Frame()
	for _, field := range []string{"Bucket", "Region", "Access key ID", "Secret access key", "Session token (optional)", "Use path-style addressing"} {
		if !tt.HasText(field) {
			t.Errorf("missing field %q in the S3 connection editor", field)
		}
	}
}

func TestStorageProviderSelectionOnNarrowWorkspace(t *testing.T) {
	a := New()
	a.Settings.Language = domain.LanguageEnglish
	a.Section = SectionStorage
	tt := ui.NewTester(func(c *ui.Context) { a.storageView(c, true) }, 320, 690)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	for _, label := range []string{"Add WebDAV", "Add SMB", "Add S3"} {
		rect, found := tt.Find(label)
		if !found || rect.X < 0 || rect.X+rect.W > 320 {
			t.Fatalf("storage action %q does not fit: %+v", label, rect)
		}
	}
	click("Add SMB")
	tt.Frame()
	draft := a.storage.draft
	if draft == nil || draft.Protocol != domain.StorageSMB || draft.SMBPort != "445" || !tt.HasText("Share name") {
		t.Fatal("SMB editor did not open with the default port")
	}
	click("Cancel")
	click("Add S3")
	draft = a.storage.draft
	draft.Endpoint = "https://previous.example"
	draft.AccessKey, draft.SecretKey, draft.SessionToken = "old-id", "old-secret", "old-token"
	click("Amazon S3 or compatible")
	click("Cloudflare R2")
	tt.Frame()
	if draft.S3Provider != domain.S3R2 || !tt.HasText("Cloudflare account ID") || tt.HasText("Use path-style addressing") {
		t.Fatal("selecting R2 did not update the form")
	}
	if draft.Endpoint != "" || draft.AccessKey != "" || draft.SecretKey != "" || draft.SessionToken != "" {
		t.Fatal("switching providers reused the original endpoint or credentials")
	}
}
