package app

import (
	"log"
	"sync"

	"github.com/egoist/mygo/ui"

	"netdog/public"
)

var workspaceIcon = sync.OnceValue(func() *ui.Bitmap {
	icon, err := ui.DecodeBitmapScaled(public.AppIconPNG, 128)
	if err != nil {
		log.Printf("workspace icon: %v", err)
	}
	return icon
})

func workspaceBrandIcon(c *ui.Context) {
	if icon := workspaceIcon(); icon != nil {
		ui.Image(c, icon).Size(32, 32).Shrink(0).Role(ui.RoleNone)
	}
}

var (
	iconBack         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m11 5-7 7 7 7m-7-7h16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	iconRefresh      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M20 4v5h-5m5 0a8 8 0 1 0 0 6"/></svg>`))
	iconClock        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M12 6.5V12l4 2.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	iconDatabase     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><ellipse cx="12" cy="6" rx="8" ry="3" fill="none" stroke="currentColor" stroke-width="1.8"/><path fill="none" stroke="currentColor" stroke-width="1.8" d="M4 6v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/></svg>`))
	iconHosts        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M4 5.5h16v5H4zM4 13.5h16v5H4zM7 8h.01M7 16h.01M16 8h2M16 16h2"/></svg>`))
	iconKeychain     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M14.5 9.5a4 4 0 1 0-3.7 2.4L4 18.7V21h3l1-1v-2h2v-2h2.3l1.2-1.2a4 4 0 0 0 1-5.3Z"/></svg>`))
	iconSnippets     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="m8 8-4 4 4 4m8-8 4 4-4 4M14 5l-4 14"/></svg>`))
	iconPorts        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M5 7h11a3 3 0 0 1 0 6H8a3 3 0 0 0 0 6h11M4 7h.01M20 19h.01"/></svg>`))
	iconKnownHosts   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M12 3 4.5 6v5.5c0 4.5 3.1 7.8 7.5 9.5 4.4-1.7 7.5-5 7.5-9.5V6L12 3Zm-2.5 8.5 1.8 1.8 3.6-4"/></svg>`))
	iconSettings     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M9.6 3.5h4.8l.6 2.3 2.1 1.2 2.3-.7 2.4 4.1-1.7 1.7v2.4l1.7 1.7-2.4 4.1-2.3-.7-2.1 1.2-.6 2.3H9.6l-.6-2.3-2.1-1.2-2.3.7-2.4-4.1 1.7-1.7v-2.4L2.2 10.4l2.4-4.1 2.3.7 2.1-1.2.6-2.3Z"/><circle cx="12" cy="12.5" r="3" fill="none" stroke="currentColor" stroke-width="1.8"/></svg>`))
	iconSearch       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><circle cx="10.8" cy="10.8" r="6.3" fill="none" stroke="currentColor" stroke-width="1.8"/><path stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="m16 16 4 4"/></svg>`))
	iconPlus         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="M12 5v14M5 12h14"/></svg>`))
	iconSidebar      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect x="3" y="4.5" width="18" height="15" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><path stroke="currentColor" stroke-width="1.8" d="M9 4.5v15"/></svg>`))
	iconTerminal     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="m5 7 5 5-5 5m8 0h6"/></svg>`))
	iconDesktop      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="13" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M12 17v4M8 21h8" fill="none" stroke="currentColor" stroke-linecap="round" stroke-width="1.8"/></svg>`))
	iconClose        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="m6 6 12 12M18 6 6 18"/></svg>`))
	iconFolderClosed = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" d="M3.5 7.5A1.5 1.5 0 0 1 5 6h4l2 2h8a1.5 1.5 0 0 1 1.5 1.5v9A1.5 1.5 0 0 1 19 20H5a1.5 1.5 0 0 1-1.5-1.5v-11Z"/></svg>`))
	iconFile         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" d="M13 3.5H6.5a1 1 0 0 0-1 1v15a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1V9l-5.5-5.5Z"/><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" d="M13 3.5V9h5.5"/></svg>`))
	iconPlug         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M9 3v5m6-5v5M7 8h10v3a5 5 0 0 1-5 5v5h-2v-5a5 5 0 0 1-3-4.6V8Z"/></svg>`))
	iconLink         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="m10 7 2.5-2.5a4 4 0 1 1 5.7 5.7L16 12.4m-2 4.6-2.5 2.5a4 4 0 1 1-5.7-5.7L8 11.6m1 3.4 6-6"/></svg>`))
	iconDrive        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="m3.5 14 3-8a2 2 0 0 1 2-1.3h7a2 2 0 0 1 2 1.3l3 8M7 16.5h.1m3.4 0h.1"/><rect x="3.5" y="12.5" width="17" height="7.5" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/></svg>`))
	iconContainer    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M12 3.5 20 8v8l-8 4.5L4 16V8l8-4.5ZM4 8l8 4.5L20 8m-8 4.5v8M8 5.75l8 4.5"/></svg>`))
	iconCheck        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="m5 12 4 4L19 6"/></svg>`))
	iconMinus        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" d="M6 12h12"/></svg>`))
	iconAlert        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M12 3.5 21 20H3L12 3.5Zm0 6v4.5m0 2.5h.01"/></svg>`))
)
