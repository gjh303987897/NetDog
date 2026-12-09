package domain

import (
	"encoding/json"
	"testing"
)

func TestTerminalBackgroundDefaultsAndAppearanceIndependence(t *testing.T) {
	var settings Settings
	if err := json.Unmarshal([]byte(`{"terminalBackgrounds":{"dark":{"strength":67,"appStrength":40,"contain":true,"protectionDisabled":true},"light":{"strength":-1,"appStrength":101}}}`), &settings); err != nil {
		t.Fatal(err)
	}
	backgrounds := NormalizeSettings(settings).TerminalBackgrounds
	if light := backgrounds.For(false); light.ImageStrength() != 18 || light.AppImageStrength() != 28 || light.ProtectionDisabled || light.Contain {
		t.Fatalf("light defaults were not preserved: %+v", light)
	}
	if dark := backgrounds.For(true); dark.ImageStrength() != 67 || dark.AppImageStrength() != 40 || !dark.ProtectionDisabled || !dark.Contain {
		t.Fatalf("dark options were lost: %+v", dark)
	}
	if got := DefaultSettings().TerminalBackgrounds; got.WholeApp || got.Light.ImageStrength() != 18 || got.Dark.ImageStrength() != 18 {
		t.Fatalf("old vaults should start with default strengths: %+v", got)
	}
}
