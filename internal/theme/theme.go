package theme

import "github.com/egoist/mygo/ui"

// Palette contains Netcatty-specific colors layered over MyGo's accessible
// widget theme.
type Palette struct {
	Sidebar     ui.Color
	SidebarLine ui.Color
	Panel       ui.Color
	PanelRaised ui.Color
	Status      ui.Color
}

// For returns the Netcatty theme for the requested appearance.
func For(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#0b1015")
		t.Surface = ui.Hex("#151c24")
		t.SurfaceHover = ui.Hex("#1d2732")
		t.SurfacePressed = ui.Hex("#263441")
		t.Border = ui.Hex("#26313d")
		t.Text = ui.Hex("#e7edf4")
		t.TextMuted = ui.Hex("#8e9baa")
		t.Accent = ui.Hex("#3b9eff")
		t.AccentHover = ui.Hex("#65b4ff")
		t.AccentPressed = ui.Hex("#258be6")
		t.AccentText = ui.Hex("#06111d")
		t.Danger = ui.Hex("#ff6b72")
		t.Warning = ui.Hex("#f4b860")
		t.Success = ui.Hex("#5fd39a")
		t.Selection = ui.RGBA(59, 158, 255, 0.34)
		t.Focus = ui.RGBA(59, 158, 255, 0.68)
		t.Radius = 7
		t.Spacing = 4
		return t
	}

	t := ui.LightTheme()
	t.Background = ui.Hex("#f7f9fb")
	t.Surface = ui.Hex("#eef2f6")
	t.SurfaceHover = ui.Hex("#e4eaf0")
	t.SurfacePressed = ui.Hex("#d8e0e8")
	t.Border = ui.Hex("#cbd5df")
	t.Text = ui.Hex("#14202b")
	t.TextMuted = ui.Hex("#5e6d7b")
	t.Accent = ui.Hex("#0878d1")
	t.AccentHover = ui.Hex("#0569b8")
	t.AccentPressed = ui.Hex("#045a9e")
	t.AccentText = ui.Hex("#ffffff")
	t.Danger = ui.Hex("#c93f47")
	t.Warning = ui.Hex("#a96900")
	t.Success = ui.Hex("#147a4c")
	t.Selection = ui.RGBA(8, 120, 209, 0.22)
	t.Focus = ui.RGBA(8, 120, 209, 0.55)
	t.Radius = 7
	t.Spacing = 4
	return t
}

// Colors returns the structural surfaces for the requested appearance.
func Colors(dark bool) Palette {
	if dark {
		return Palette{
			Sidebar:     ui.Hex("#0f161e"),
			SidebarLine: ui.Hex("#1d2935"),
			Panel:       ui.Hex("#0b1015"),
			PanelRaised: ui.Hex("#151c24"),
			Status:      ui.Hex("#0f161e"),
		}
	}
	return Palette{
		Sidebar:     ui.Hex("#eef3f8"),
		SidebarLine: ui.Hex("#d8e1e9"),
		Panel:       ui.Hex("#f7f9fb"),
		PanelRaised: ui.Hex("#ffffff"),
		Status:      ui.Hex("#eef3f8"),
	}
}
