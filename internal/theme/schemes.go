package theme

import (
	"math"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

type schemeColors struct {
	tint, accent, hover, pressed ui.Color
}

var schemes = map[domain.ColorScheme]struct{ light, dark schemeColors }{
	domain.ColorSchemeGraphite: {
		light: schemeColors{ui.Hex("#adadad"), ui.Hex("#4a515a"), ui.Hex("#3f454d"), ui.Hex("#333940")},
		dark:  schemeColors{ui.Hex("#626262"), ui.Hex("#b8bec7"), ui.Hex("#cbd1d8"), ui.Hex("#aeb5be")},
	},
	domain.ColorSchemeForest: {
		light: schemeColors{ui.Hex("#9dc4a7"), ui.Hex("#23654a"), ui.Hex("#19583e"), ui.Hex("#164f39")},
		dark:  schemeColors{ui.Hex("#254b38"), ui.Hex("#71c99d"), ui.Hex("#8adcb1"), ui.Hex("#65bc90")},
	},
	domain.ColorSchemeViolet: {
		light: schemeColors{ui.Hex("#bbaddb"), ui.Hex("#6744a0"), ui.Hex("#59378f"), ui.Hex("#4d2e80")},
		dark:  schemeColors{ui.Hex("#4f3b65"), ui.Hex("#ba9aec"), ui.Hex("#cdb4fa"), ui.Hex("#ac8be0")},
	},
	domain.ColorSchemeAmber: {
		light: schemeColors{ui.Hex("#d4b083"), ui.Hex("#855319"), ui.Hex("#774714"), ui.Hex("#663c11")},
		dark:  schemeColors{ui.Hex("#5a4126"), ui.Hex("#edb773"), ui.Hex("#ffca8e"), ui.Hex("#dca45e")},
	},
	domain.ColorSchemeOcean: {
		light: schemeColors{ui.Hex("#8fb4e4"), ui.Hex("#2957a4"), ui.Hex("#20498e"), ui.Hex("#193d7a")},
		dark:  schemeColors{ui.Hex("#264773"), ui.Hex("#8bb5ff"), ui.Hex("#a8c7ff"), ui.Hex("#78a2eb")},
	},
	domain.ColorSchemeTeal: {
		light: schemeColors{ui.Hex("#7cc9ce"), ui.Hex("#086c74"), ui.Hex("#075e65"), ui.Hex("#065159")},
		dark:  schemeColors{ui.Hex("#205354"), ui.Hex("#68d8d7"), ui.Hex("#85e5e3"), ui.Hex("#55c6c6")},
	},
	domain.ColorSchemeRose: {
		light: schemeColors{ui.Hex("#e3a6bf"), ui.Hex("#9c3469"), ui.Hex("#892b5c"), ui.Hex("#75234e")},
		dark:  schemeColors{ui.Hex("#60364a"), ui.Hex("#f0a0c2"), ui.Hex("#ffb7d5"), ui.Hex("#df8cad")},
	},
	domain.ColorSchemeTerracotta: {
		light: schemeColors{ui.Hex("#dfa38d"), ui.Hex("#a3422b"), ui.Hex("#913725"), ui.Hex("#7b2e1e")},
		dark:  schemeColors{ui.Hex("#673b30"), ui.Hex("#ffa184"), ui.Hex("#ffb59b"), ui.Hex("#ea8e72")},
	},
	domain.ColorSchemeOlive: {
		light: schemeColors{ui.Hex("#bac28b"), ui.Hex("#596821"), ui.Hex("#4c591b"), ui.Hex("#414b15")},
		dark:  schemeColors{ui.Hex("#414c28"), ui.Hex("#bacd7a"), ui.Hex("#cddd91"), ui.Hex("#a9bb69")},
	},
}

// ForScheme returns the widget theme and the structural surfaces for an appearance.
func ForScheme(scheme domain.ColorScheme, dark, glass bool) (*ui.Theme, Palette) {
	t := ForStyle(dark, glass)
	palette := ColorsForStyle(dark, glass)
	s, ok := schemes[scheme]
	if !ok {
		return t, palette
	}
	colors := s.light
	accentText := ui.Hex("#ffffff")
	selection, focus := float32(0.22), float32(0.55)
	if dark {
		colors = s.dark
		accentText = ui.Hex("#111318")
		selection, focus = 0.34, 0.68
	}
	tintSurfaces(t, &palette, colors.tint)
	t.Accent, t.AccentHover, t.AccentPressed = colors.accent, colors.hover, colors.pressed
	t.AccentText = accentText
	t.Selection, t.Focus = colors.accent.Alpha(selection), colors.accent.Alpha(focus)
	return t, palette
}

// ForCustomScheme derives both appearances from the same user color.
func ForCustomScheme(value string, dark, glass bool) (*ui.Theme, Palette) {
	t := ForStyle(dark, glass)
	palette := ColorsForStyle(dark, glass)
	value = domain.NormalizeCustomAccent(value)
	if value == "" {
		return t, palette
	}
	color := ui.Hex(value).Over(t.Accent)
	tintSurfaces(t, &palette, color)
	black, white := ui.RGB(0, 0, 0), ui.RGB(255, 255, 255)
	target, text := black, white
	if dark {
		target, text = white, black
	}
	// The accent is used for text on panels and as a fill under text.
	backgrounds := [...]ui.Color{t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed, palette.Sidebar, palette.Panel, palette.PanelRaised, text}
	readable := func(color ui.Color) ui.Color {
		for step := range 101 {
			candidate := color.Mix(target, float32(step)/100)
			safe := true
			for _, bg := range backgrounds {
				if ContrastRatio(candidate, bg) < 4.5 {
					safe = false
					break
				}
			}
			if safe {
				return candidate
			}
		}
		return target
	}
	t.Accent = readable(color)
	t.AccentHover = readable(t.Accent.Mix(target, 0.15))
	t.AccentPressed = readable(t.Accent.Mix(target, 0.27))
	t.AccentText = text
	selection, focus := float32(0.22), float32(0.55)
	if dark {
		selection, focus = 0.34, 0.68
	}
	t.Selection, t.Focus = t.Accent.Alpha(selection), t.Accent.Alpha(focus)
	return t, palette
}

func tintSurfaces(t *ui.Theme, palette *Palette, color ui.Color) {
	// Start from neutrals of the same brightness to keep the surface
	// hierarchy of each style while giving it the selected hue.
	tint := func(c ui.Color, amount float32) ui.Color {
		gray := uint8((2126*int(c.R) + 7152*int(c.G) + 722*int(c.B) + 5000) / 10000)
		return ui.RGB(gray, gray, gray).Mix(color, amount)
	}
	t.Background = tint(t.Background, 0.12)
	t.Surface = tint(t.Surface, 0.19)
	t.SurfaceHover = tint(t.SurfaceHover, 0.22)
	t.SurfacePressed = tint(t.SurfacePressed, 0.26)
	t.Border = tint(t.Border, 0.22)
	palette.Sidebar = tint(palette.Sidebar, 0.22)
	palette.SidebarLine = tint(palette.SidebarLine, 0.22)
	palette.Panel = tint(palette.Panel, 0.09)
	palette.PanelRaised = tint(palette.PanelRaised, 0.17)
}

func ContrastRatio(a, b ui.Color) float64 {
	linear := func(n uint8) float64 {
		s := float64(n) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	luminance := func(c ui.Color) float64 {
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
	}
	l, r := luminance(a), luminance(b)
	return (max(l, r) + 0.05) / (min(l, r) + 0.05)
}
