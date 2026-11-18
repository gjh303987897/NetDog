package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

func TestMobileStorageWorkspaceEntry(t *testing.T) {
	for _, tc := range []struct {
		name, platform string
		width          int
	}{
		{name: "Android", platform: "android", width: 360},
		{name: "iPhone", platform: "ios", width: 390},
		{name: "iPad", platform: "ios", width: 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.MobileWindowOptions(tc.platform)
			a.Settings.Language = domain.LanguageEnglish
			tt := ui.NewTester(a.View, tc.width, 760)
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
		})
	}
}
