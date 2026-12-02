package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

// NetDog draws these symbols on a shared 24-point grid for use on cards and tabs.
var databaseBrandIcons = map[domain.DatabaseEngine]struct {
	icon *ui.SVG
	tint ui.Color
}{
	domain.PostgreSQL: {
		tint: ui.Hex("#315a86"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M4 13v5h3v-3h3v3h3l1-4c1.3-.5 2-1.6 2-3m-12 2c0-4 2.8-7 7-7h2a5 5 0 0 1 5 5v4a1.5 1.5 0 0 0 3 0v-1M4 12l-1 2m12-5h.01"/>
		</svg>`)),
	},
	domain.MySQL: {
		tint: ui.Hex("#176a76"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M3.5 18.5c3.2-1.2 5.3-3.6 6.7-6.6C11.6 8.8 13.6 7 17 7h1.4L21 8.2l-3.1 1.4c-.7.4-1.1 1.4-1.5 2.2-1.2 2.6-3.5 4.6-6.4 5.5l.5 3.2-2.9-2.4c-1.4.4-2.8.6-4.1.4ZM12 9.1l-1.7-2.6 3.9.9m-.5 7.9 1 1.9-3.3-.6M16.1 9.2h.01"/>
		</svg>`)),
	},
	domain.MariaDB: {
		tint: ui.Hex("#76523a"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M6 13c0-4.4 2.5-7 6-7s6 2.6 6 7c0 3.8-2.7 6-6 6s-6-2.2-6-6ZM3.5 12.5l4 1m-4 2.5 4-1m13-2.5-4 1m4 2.5-4-1m-7-4h.01m4.98 0h.01M10.5 14h3l-1.5 1.5z"/>
		</svg>`)),
	},
	domain.SQLite: {
		tint: ui.Hex("#285f9b"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M9.5 20H4V4h8l4 4v2M12 4v4h4M7 11h4m-4 4h2m2 5c2-4.5 5-8 10-10-1 4-3.5 7.5-8 8l-2 2Z"/>
		</svg>`)),
	},
	domain.Oracle: {
		tint: ui.Hex("#a43c27"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<rect x="8" y="4" width="8" height="5" rx="1" fill="none" stroke="currentColor" stroke-width="1.8"/>
			<rect x="3" y="15" width="7" height="5" rx="1" fill="none" stroke="currentColor" stroke-width="1.8"/>
			<rect x="14" y="15" width="7" height="5" rx="1" fill="none" stroke="currentColor" stroke-width="1.8"/>
			<path d="M12 9v3m-5.5 3v-3h11v3" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/>
		</svg>`)),
	},
	domain.SQLServer: {
		tint: ui.Hex("#684887"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<rect x="4" y="5" width="16" height="14" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/>
			<path d="M4 10h16M4 14.5h16M10 10v9m5-9v9" fill="none" stroke="currentColor" stroke-width="1.8"/>
		</svg>`)),
	},
	domain.MongoDB: {
		tint: ui.Hex("#286949"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M6 17C4.5 9.7 11 5 20 5c-.8 8.6-4.7 13.5-12 12.5H6Zm-2 3 9-8"/>
		</svg>`)),
	},
	domain.Redis: {
		tint: ui.Hex("#a82c49"),
		icon: ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
			<rect x="7" y="7" width="10" height="10" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.8"/>
			<path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
				d="M4 9.5h3m-3 5h3m10-5h3m-3 5h3M9.5 4v3m5-3v3m-5 10v3m5-3v3m-2-11-2 3h3l-2 3"/>
		</svg>`)),
	},
}

func databaseBrandIcon(engine domain.DatabaseEngine) (*ui.SVG, ui.Color) {
	if brand, ok := databaseBrandIcons[engine]; ok {
		return brand.icon, brand.tint
	}
	return iconDatabase, connectionDatabaseTint
}
