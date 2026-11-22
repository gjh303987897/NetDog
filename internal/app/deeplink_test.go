package app

import "testing"

func TestHandleDeepLinkSettingsAndHost(t *testing.T) {
	app := newTestApp()
	app.HandleDeepLink("netdog://settings")
	if app.Section != SectionSettings {
		t.Fatalf("section = %q", app.Section)
	}
	app.HandleDeepLink("netdog://host/edge-1")
	if app.Selected != "edge-1" || app.notice.Empty() {
		t.Fatalf("selected = %q notice = %q", app.Selected, app.notice)
	}
	app.HandleDeepLink("netcatty://settings")
	if app.Section != SectionSettings {
		t.Fatalf("legacy link section = %q", app.Section)
	}
}

func TestHandleDeepLinkMissingHost(t *testing.T) {
	app := New()
	app.HandleDeepLink("netdog://host/missing")
	if app.notice.Text("en") != "Host not found: missing" {
		t.Fatalf("notice = %q", app.notice)
	}
}
