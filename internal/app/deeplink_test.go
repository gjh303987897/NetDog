package app

import "testing"

func TestHandleDeepLinkSettingsAndHost(t *testing.T) {
	app := newTestApp()
	app.HandleDeepLink("netcatty://settings")
	if app.Section != SectionSettings {
		t.Fatalf("section = %q", app.Section)
	}
	app.HandleDeepLink("netcatty://host/edge-1")
	if app.Selected != "edge-1" || app.notice.Empty() {
		t.Fatalf("selected = %q notice = %q", app.Selected, app.notice)
	}
}

func TestHandleDeepLinkMissingHost(t *testing.T) {
	app := New()
	app.HandleDeepLink("netcatty://host/missing")
	if app.notice.Text("en") != "Host not found: missing" {
		t.Fatalf("notice = %q", app.notice)
	}
}
