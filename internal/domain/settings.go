package domain

import (
	"maps"
	"strings"
)

// ThemeMode selects the application appearance.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// ColorScheme selects the application's palette within either theme mode.
type ColorScheme string

const (
	ColorSchemeDefault    ColorScheme = "default"
	ColorSchemeGraphite   ColorScheme = "graphite"
	ColorSchemeForest     ColorScheme = "forest"
	ColorSchemeViolet     ColorScheme = "violet"
	ColorSchemeAmber      ColorScheme = "amber"
	ColorSchemeOcean      ColorScheme = "ocean"
	ColorSchemeTeal       ColorScheme = "teal"
	ColorSchemeRose       ColorScheme = "rose"
	ColorSchemeTerracotta ColorScheme = "terracotta"
	ColorSchemeOlive      ColorScheme = "olive"
	ColorSchemeCustom     ColorScheme = "custom"
)

func NormalizeColorScheme(scheme ColorScheme) ColorScheme {
	switch scheme {
	case ColorSchemeGraphite, ColorSchemeForest, ColorSchemeViolet, ColorSchemeAmber,
		ColorSchemeOcean, ColorSchemeTeal, ColorSchemeRose, ColorSchemeTerracotta, ColorSchemeOlive, ColorSchemeCustom:
		return scheme
	default:
		return ColorSchemeDefault
	}
}

// NormalizeCustomAccent validates stored RGB and RGBA values before rendering.
func NormalizeCustomAccent(value string) string {
	hex := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "#")
	if len(hex) != 6 && len(hex) != 8 || strings.ContainsFunc(hex, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'f')
	}) {
		return ""
	}
	if len(hex) == 8 {
		hex = strings.TrimSuffix(hex, "ff")
	}
	return "#" + hex
}

type InterfaceFont string
type TerminalFont string

const (
	InterfaceFontSystem          InterfaceFont = ""
	InterfaceFontInter           InterfaceFont = "inter"
	InterfaceFontJetBrainsMonoNL InterfaceFont = "jetbrains-mono-nl"
	InterfaceFontSarasaFixedSC   InterfaceFont = "sarasa-fixed-sc"
	InterfaceFontNotoSansSC      InterfaceFont = "noto-sans-sc"
	InterfaceFontGeistSans       InterfaceFont = "geist-sans"
	InterfaceFontGeistMono       InterfaceFont = "geist-mono"

	TerminalFontSystem          = TerminalFont(InterfaceFontSystem)
	TerminalFontInter           = TerminalFont(InterfaceFontInter)
	TerminalFontJetBrainsMonoNL = TerminalFont(InterfaceFontJetBrainsMonoNL)
	TerminalFontSarasaFixedSC   = TerminalFont(InterfaceFontSarasaFixedSC)
	TerminalFontNotoSansSC      = TerminalFont(InterfaceFontNotoSansSC)
	TerminalFontGeistSans       = TerminalFont(InterfaceFontGeistSans)
	TerminalFontGeistMono       = TerminalFont(InterfaceFontGeistMono)
)

func NormalizeInterfaceFont(font InterfaceFont) InterfaceFont {
	switch font {
	case InterfaceFontInter, InterfaceFontJetBrainsMonoNL, InterfaceFontSarasaFixedSC,
		InterfaceFontNotoSansSC, InterfaceFontGeistSans, InterfaceFontGeistMono:
		return font
	default:
		return InterfaceFontSystem
	}
}

func NormalizeTerminalFont(font TerminalFont) TerminalFont {
	return TerminalFont(NormalizeInterfaceFont(InterfaceFont(font)))
}

// UIStyle selects control styling independently from light/dark appearance.
type UIStyle string

const (
	UIStyleAuto    UIStyle = "auto"
	UIStyleClassic UIStyle = "classic"
	UIStyleGlass   UIStyle = "glass"
)

func NormalizeUIStyle(style UIStyle) UIStyle {
	switch style {
	case UIStyleClassic, UIStyleGlass:
		return style
	default:
		return UIStyleAuto
	}
}

// ResolveUIStyle follows actual system capability in auto mode. Explicit
// glass uses the host renderer even where the OS has no native material.
func ResolveUIStyle(style UIStyle, platform string, nativeGlass bool) UIStyle {
	style = NormalizeUIStyle(style)
	if style == UIStyleAuto {
		if platform == "darwin" && nativeGlass {
			return UIStyleGlass
		}
		return UIStyleClassic
	}
	return style
}

type FileManagerMode string

const (
	FileManagerGraphical FileManagerMode = "graphical"
	FileManagerTerminal  FileManagerMode = "terminal"
)

func NormalizeFileManagerMode(mode FileManagerMode) FileManagerMode {
	switch mode {
	case FileManagerGraphical, FileManagerTerminal:
		return mode
	default:
		return ""
	}
}

func (s Settings) ResolvedFileManagerMode(mobile bool) FileManagerMode {
	if mode := NormalizeFileManagerMode(s.FileManagerMode); mode != "" {
		return mode
	}
	if mobile {
		return FileManagerGraphical
	}
	return FileManagerTerminal
}

// Settings is native application configuration.
type Settings struct {
	Language             string                      `json:"language,omitempty"`
	ThemeMode            ThemeMode                   `json:"themeMode,omitempty"`
	ColorScheme          ColorScheme                 `json:"colorScheme,omitempty"`
	CustomAccent         string                      `json:"customAccent,omitempty"`
	InterfaceFont        InterfaceFont               `json:"interfaceFont,omitempty"`
	TerminalFont         TerminalFont                `json:"terminalFont,omitempty"`
	UIStyle              UIStyle                     `json:"uiStyle,omitempty"`
	SidebarHidden        bool                        `json:"sidebarHidden,omitempty"`
	FileManagerMode      FileManagerMode             `json:"fileManagerMode,omitempty"`
	FilePreviewDisabled  bool                        `json:"filePreviewDisabled,omitempty"`
	Shortcuts            map[ShortcutAction]Shortcut `json:"shortcuts,omitempty"`
	VerifyHostKeys       bool                        `json:"verifyHostKeys"`
	ConfirmMultiline     bool                        `json:"confirmMultilinePaste"`
	SSHAutoReconnect     bool                        `json:"sshAutoReconnect"`
	SSHReconnectAttempts int                         `json:"sshReconnectAttempts,omitempty"`
	SSHReconnectSeconds  int                         `json:"sshReconnectSeconds,omitempty"`
	SSHUseTmux           bool                        `json:"sshUseTmux,omitempty"` // Kept for vault compatibility. New sessions choose their own mode.
	RestoreSessions      bool                        `json:"restoreSessions"`
	DefaultShell         string                      `json:"defaultShell,omitempty"`
	ScrollbackLines      int                         `json:"scrollbackLines"`
	TerminalBackgrounds  TerminalBackgrounds         `json:"terminalBackgrounds,omitzero"`
	TerminalFontSize     float32                     `json:"terminalFontSize"`
	SyncToken            string                      `json:"syncToken,omitempty"`
	SyncGistID           string                      `json:"syncGistId,omitempty"`
	AutoSync             bool                        `json:"autoSync,omitempty"`
	SyncMinutes          int                         `json:"syncMinutes,omitempty"`
	SyncUpdatedAt        int64                       `json:"syncUpdatedAt,omitempty"`

	TerminalOutputDisabled        bool              `json:"terminalOutputDisabled,omitempty"`
	TerminalCommandOutputDisabled map[string]bool   `json:"terminalCommandOutputDisabled,omitempty"`
	TerminalEnhancementsDisabled  bool              `json:"terminalEnhancementsDisabled,omitempty"`
	TerminalLogDisabled           bool              `json:"terminalLogDisabled,omitempty"`
	TerminalStatusDisabled        bool              `json:"terminalStatusDisabled,omitempty"`
	TerminalTelemetry             TerminalTelemetry `json:"terminalTelemetry,omitzero"`
}

// TerminalCommandOutputEnabled reads the individual preference, independently
// of the master switch, so a paused setting can still be edited.
func (s Settings) TerminalCommandOutputEnabled(command string) bool {
	return !s.TerminalCommandOutputDisabled[command]
}

func (s *Settings) SetTerminalCommandOutputEnabled(command string, enabled bool) {
	if command == "" || s.TerminalCommandOutputEnabled(command) == enabled {
		return
	}
	disabled := maps.Clone(s.TerminalCommandOutputDisabled)
	if enabled {
		delete(disabled, command)
	} else {
		if disabled == nil {
			disabled = make(map[string]bool)
		}
		disabled[command] = true
	}
	if len(disabled) == 0 {
		disabled = nil
	}
	s.TerminalCommandOutputDisabled = disabled
}

// DefaultSettings returns safe defaults matching the former renderer.
func DefaultSettings() Settings {
	return Settings{
		Language:             LanguageSystem,
		ThemeMode:            ThemeSystem,
		ColorScheme:          ColorSchemeDefault,
		UIStyle:              UIStyleAuto,
		VerifyHostKeys:       true,
		ConfirmMultiline:     true,
		SSHAutoReconnect:     true,
		SSHReconnectAttempts: DefaultSSHReconnectAttempts,
		SSHReconnectSeconds:  DefaultSSHReconnectSeconds,
		RestoreSessions:      true,
		ScrollbackLines:      3000,
		TerminalFontSize:     13,
		SyncMinutes:          15,
	}
}

// NormalizeSettings fills missing values and clamps ranges.
func NormalizeSettings(settings Settings) Settings {
	settings.TerminalTelemetry = settings.TerminalTelemetry.Normalized()
	settings.TerminalBackgrounds.Light = settings.TerminalBackgrounds.Light.Normalized()
	settings.TerminalBackgrounds.Dark = settings.TerminalBackgrounds.Dark.Normalized()
	settings.SSHReconnectAttempts, settings.SSHReconnectSeconds = settings.SSHReconnectLimits()
	settings.Shortcuts = NormalizeShortcutOverrides(settings.Shortcuts)
	settings.Language = NormalizeLanguage(settings.Language)
	settings.ColorScheme = NormalizeColorScheme(settings.ColorScheme)
	settings.CustomAccent = NormalizeCustomAccent(settings.CustomAccent)
	if settings.ColorScheme == ColorSchemeCustom && settings.CustomAccent == "" {
		settings.ColorScheme = ColorSchemeDefault
	}
	settings.InterfaceFont = NormalizeInterfaceFont(settings.InterfaceFont)
	settings.TerminalFont = NormalizeTerminalFont(settings.TerminalFont)
	settings.UIStyle = NormalizeUIStyle(settings.UIStyle)
	settings.FileManagerMode = NormalizeFileManagerMode(settings.FileManagerMode)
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
	settings.SyncToken = strings.TrimSpace(settings.SyncToken)
	settings.SyncGistID = strings.TrimSpace(settings.SyncGistID)
	if settings.SyncMinutes < 1 || settings.SyncMinutes > 1440 {
		settings.SyncMinutes = 15
	}
	return settings
}

const (
	DefaultSSHReconnectAttempts = 5
	DefaultSSHReconnectSeconds  = 60
	MaxSSHReconnectAttempts     = 20
	MaxSSHReconnectSeconds      = 300
)

func (s Settings) SSHReconnectLimits() (attempts, seconds int) {
	attempts, seconds = s.SSHReconnectAttempts, s.SSHReconnectSeconds
	if attempts < 1 {
		attempts = DefaultSSHReconnectAttempts
	}
	if seconds < 1 {
		seconds = DefaultSSHReconnectSeconds
	}
	return min(attempts, MaxSSHReconnectAttempts), min(seconds, MaxSSHReconnectSeconds)
}

const (
	LanguageSystem  = "system"
	LanguageEnglish = "en"
	LanguageChinese = "zh-Hans"
)

// NormalizeLanguage accepts older region tags while keeping the saved
// preference restricted to languages the application ships.
func NormalizeLanguage(language string) string {
	tag := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(language), "_", "-"))
	switch tag {
	case "en", "en-us", "en-gb":
		return LanguageEnglish
	case "zh", "zh-cn", "zh-sg", "zh-hans", "zh-hans-cn", "zh-hans-sg":
		return LanguageChinese
	default:
		return LanguageSystem
	}
}
