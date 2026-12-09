package theme

import "testing"

func TestCustomSchemeContrast(t *testing.T) {
	for _, color := range []string{"#000000", "#ffffff", "#ffeb00", "#0026ff", "#ff204080"} {
		for _, dark := range []bool{false, true} {
			for _, glass := range []bool{false, true} {
				widgets, colors := ForCustomScheme(color, dark, glass)
				if ContrastRatio(widgets.Accent, colors.Panel) < 4.5 ||
					ContrastRatio(widgets.Accent, colors.Sidebar) < 4.5 ||
					ContrastRatio(widgets.AccentText, widgets.Accent) < 4.5 ||
					ContrastRatio(widgets.AccentText, widgets.AccentHover) < 4.5 ||
					ContrastRatio(widgets.AccentText, widgets.AccentPressed) < 4.5 {
					t.Errorf("custom color %s is unreadable (dark=%v, glass=%v)", color, dark, glass)
				}
			}
		}
	}
}
