package domain

import "strings"

// ThemeMode selects the application appearance.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// TitleBarMode selects whether session tabs share the window's title bar.
type TitleBarMode string

const (
	TitleBarAuto       TitleBarMode = "auto"
	TitleBarSystem     TitleBarMode = "system"
	TitleBarIntegrated TitleBarMode = "integrated"
)

// ResolveTitleBar chooses a concrete style. Unknown or missing preferences
// follow the platform default, including vaults saved before this setting.
func ResolveTitleBar(mode TitleBarMode, platform string) TitleBarMode {
	switch mode {
	case TitleBarSystem, TitleBarIntegrated:
		return mode
	default:
		if platform == "darwin" || platform == "windows" {
			return TitleBarIntegrated
		}
		return TitleBarSystem
	}
}

// Settings is native application configuration.
type Settings struct {
	ThemeMode        ThemeMode    `json:"themeMode,omitempty"`
	TitleBarMode     TitleBarMode `json:"titleBarMode,omitempty"`
	VerifyHostKeys   bool         `json:"verifyHostKeys"`
	ConfirmMultiline bool         `json:"confirmMultilinePaste"`
	SSHAutoReconnect bool         `json:"sshAutoReconnect"`
	RestoreSessions  bool         `json:"restoreSessions"`
	DefaultShell     string       `json:"defaultShell,omitempty"`
	ScrollbackLines  int          `json:"scrollbackLines"`
	TerminalFontSize float32      `json:"terminalFontSize"`
	SyncToken        string       `json:"syncToken,omitempty"`
	SyncGistID       string       `json:"syncGistId,omitempty"`
	AutoSync         bool         `json:"autoSync,omitempty"`
	SyncMinutes      int          `json:"syncMinutes,omitempty"`
	SyncUpdatedAt    int64        `json:"syncUpdatedAt,omitempty"`
	AIBaseURL        string       `json:"aiBaseUrl,omitempty"`
	AIModel          string       `json:"aiModel,omitempty"`
	AIAPIKey         string       `json:"aiApiKey,omitempty"`
	AIWriteApproval  bool         `json:"aiWriteApproval"`
}

// DefaultSettings returns safe defaults matching the former renderer.
func DefaultSettings() Settings {
	return Settings{
		ThemeMode:        ThemeSystem,
		TitleBarMode:     TitleBarAuto,
		VerifyHostKeys:   true,
		ConfirmMultiline: true,
		SSHAutoReconnect: true,
		RestoreSessions:  true,
		ScrollbackLines:  3000,
		TerminalFontSize: 13,
		SyncMinutes:      15,
		AIModel:          "gpt-4.1-mini",
		AIWriteApproval:  true,
	}
}

// NormalizeSettings fills missing values and clamps ranges.
func NormalizeSettings(settings Settings) Settings {
	switch settings.ThemeMode {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		settings.ThemeMode = ThemeSystem
	}
	switch settings.TitleBarMode {
	case TitleBarAuto, TitleBarSystem, TitleBarIntegrated:
	default:
		settings.TitleBarMode = TitleBarAuto
	}
	if settings.ScrollbackLines <= 0 {
		settings.ScrollbackLines = 3000
	}
	if settings.TerminalFontSize < 8 || settings.TerminalFontSize > 32 {
		settings.TerminalFontSize = 13
	}
	settings.DefaultShell = strings.TrimSpace(settings.DefaultShell)
	settings.SyncToken = strings.TrimSpace(settings.SyncToken)
	settings.SyncGistID = strings.TrimSpace(settings.SyncGistID)
	settings.AIBaseURL = strings.TrimSpace(settings.AIBaseURL)
	settings.AIModel = strings.TrimSpace(settings.AIModel)
	settings.AIAPIKey = strings.TrimSpace(settings.AIAPIKey)
	if settings.SyncMinutes < 1 || settings.SyncMinutes > 1440 {
		settings.SyncMinutes = 15
	}
	return settings
}
