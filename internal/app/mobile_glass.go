package app

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/iosglass"
)

type mobileGlass struct {
	navigation, addHost mobileGlassSurface
}

type mobileGlassSurface struct {
	view             iosglass.Surface
	background, tint int
	configured       bool
}

func newMobileGlass() *mobileGlass {
	if runtime.GOOS != "ios" {
		return nil
	}
	navigation, err := iosglass.NewSurface()
	if err != nil {
		return nil
	}
	addHost, err := iosglass.NewSurface()
	if err != nil {
		_ = navigation.Close()
		return nil
	}
	return &mobileGlass{
		navigation: mobileGlassSurface{view: navigation},
		addHost:    mobileGlassSurface{view: addHost},
	}
}

func (g *mobileGlass) close() {
	_ = g.navigation.view.Close()
	_ = g.addHost.view.Close()
}

func (a *App) mobileGlassEnabled() bool {
	return a.mobile.glass != nil && a.Settings.UIStyle != domain.UIStyleClassic
}

func (s *mobileGlassSurface) draw(c *ui.Context, background ui.Color, tint int) {
	rgb := mobileGlassRGB(background)
	if !s.configured || s.background != rgb || s.tint != tint {
		s.view.Configure(rgb, tint)
		s.background, s.tint, s.configured = rgb, tint, true
	}
	// Build actionable MyGo elements after the backdrop. Their hit and
	// accessibility regions stay on the same surface as the SSH terminal.
	ui.NativeView(c, s.view).Role(ui.RoleNone).ZIndex(-1).Absolute().Top(0).Right(0).Bottom(0).Left(0)
}

func mobileGlassRGB(color ui.Color) int {
	return int(color.R)<<16 | int(color.G)<<8 | int(color.B)
}

func (a *App) mobileGlassNavigation(c *ui.Context, wide bool, background ui.Color) {
	t := c.Theme()
	selected := a.mobile.page
	if wide && selected == mobileHosts {
		selected = mobileSessions
	}
	ui.Column(c.Key("mobile-glass-nav")).FillWidth().AlignItems(ui.Center).Padding(6, 12).Shrink(0).Children(func() {
		ui.Box(c).FillWidth().MaxWidth(440).Children(func() {
			a.mobile.glass.navigation.draw(c, background, -1)
			tabs := ui.Row(c).FillWidth().Role(ui.RoleTabList)
			count, index := float32(3), float32(selected)
			if wide {
				count, index = 2, index-1
			}
			position := tabs.Animate("selected-page", index, 180*time.Millisecond)
			selection := t.Text.Alpha(0.09)
			if c.Preferences().HighContrast {
				selection = t.Text.Alpha(0.20)
			}
			tabs.Draw(func(p *ui.Painter, r ui.Rect) {
				width := r.W / count
				if width > 12 && r.H > 12 {
					pill := ui.Rect{X: r.X + width*position + 6, Y: r.Y + 6, W: width - 12, H: r.H - 12}
					p.Fill(pill, selection, pill.H/2)
				}
			})
			tabs.Children(func() {
				for page, title := range []string{"Hosts", "Sessions", "Settings"} {
					page := mobilePage(page)
					if wide && page == mobileHosts {
						continue
					}
					label := a.T(title)
					button := ui.ButtonBase(c.Key(page)).Role(ui.RoleTab).Label(label).AccessSelected(page == selected).
						Grow(1).Basis(0).MinWidth(0).MinHeight(54).Padding(7, 4).Radius(26)
					button.Children(func() {
						color := t.TextMuted
						if page == selected || button.Focused() {
							color = t.Text
						}
						ui.Column(c).AlignItems(ui.Center).MinWidth(0).Gap(2).Children(func() {
							icon := [...]*ui.SVG{iconHosts, iconTerminal, iconSettings}[page]
							ui.Icon(c, icon).FontSize(17).TextColor(color).Role(ui.RoleNone)
							text := ui.Text(c, label).FontSize(max(11, t.FontSize-1)).TextColor(color).SingleLine().Role(ui.RoleNone)
							if page == selected {
								text.Bold()
							}
						})
					})
					a.navigationFeedback(c, button, false)
					if button.Clicked() {
						a.showMobilePage(page)
					}
				}
			})
		})
	})
}

func (a *App) mobileAddHost(c *ui.Context, background ui.Color) {
	label := a.T("Add host")
	if !a.mobileGlassEnabled() {
		if ui.PrimaryButton(c, label).Height(44).Clicked() {
			a.BeginNewHost()
		}
		return
	}
	ui.Box(c).Shrink(0).Children(func() {
		a.mobile.glass.addHost.draw(c, background, mobileGlassRGB(c.Theme().Accent))
		button := ui.ButtonBase(c).Label(label).MinHeight(48).Padding(7, 14).Gap(5).Radius(24)
		button.Children(func() {
			ui.Icon(c, iconPlus).FontSize(15).Role(ui.RoleNone)
			ui.Text(c, label).Bold().SingleLine().Role(ui.RoleNone)
		})
		a.navigationFeedback(c, button, false)
		if button.Clicked() {
			a.BeginNewHost()
		}
	})
}
