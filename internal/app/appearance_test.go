package app

import "testing"

func TestAppearanceIsCachedPerMode(t *testing.T) {
	app := New()
	light, _ := app.appearance(false)
	again, _ := app.appearance(false)
	if light != again {
		t.Fatal("light theme identity changed")
	}
	dark, _ := app.appearance(true)
	if dark == light {
		t.Fatal("dark mode reused the light theme")
	}
}
