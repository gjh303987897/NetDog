package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func TestMobileStorageWorkspaceEntry(t *testing.T) {
	a := New()
	a.MobileWindowOptions("ios")
	a.Settings.Language = domain.LanguageEnglish
	tt := ui.NewTester(a.View, 1024, 760)
	if err := tt.Click("Storage"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Add WebDAV") || !tt.HasText("Add SMB") || !tt.HasText("Add S3") {
		t.Fatal("storage connection actions are missing")
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Section != SectionHosts || tt.HasText("Add S3") {
		t.Fatal("back did not return to the mobile workspace")
	}
}
