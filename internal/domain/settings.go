package domain

import "strings"

// ThemeMode selects the application appearance.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// Settings is native application configuration.
type Settings struct {
	ThemeMode        ThemeMode `json:"themeMode,omitempty"`
	VerifyHostKeys   bool      `json:"verifyHostKeys"`
	ConfirmMultiline bool      `json:"confirmMultilinePaste"`
	SSHAutoReconnect bool      `json:"sshAutoReconnect"`
	RestoreSessions  bool      `json:"restoreSessions"`
	DefaultShell     string    `json:"defaultShell,omitempty"`
	ScrollbackLines  int       `json:"scrollbackLines"`
	TerminalFontSize float32   `json:"terminalFontSize"`
}

// DefaultSettings returns safe defaults matching the former renderer.
func DefaultSettings() Settings {
	return Settings{
		ThemeMode:        ThemeSystem,
		VerifyHostKeys:   true,
		ConfirmMultiline: true,
		SSHAutoReconnect: true,
		RestoreSessions:  true,
		ScrollbackLines:  3000,
		TerminalFontSize: 13,
	}
}

// NormalizeSettings fills missing values and clamps ranges.
func NormalizeSettings(settings Settings) Settings {
	switch settings.ThemeMode {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		settings.ThemeMode = ThemeSystem
	}
	if settings.ScrollbackLines <= 0 {
		settings.ScrollbackLines = 3000
	}
	if settings.TerminalFontSize < 8 || settings.TerminalFontSize > 32 {
		settings.TerminalFontSize = 13
	}
	settings.DefaultShell = strings.TrimSpace(settings.DefaultShell)
	return settings
}
