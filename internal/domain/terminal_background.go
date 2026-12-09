package domain

const (
	DefaultTerminalImageStrength = 18
	DefaultAppImageStrength      = 28
)

// TerminalBackground holds the device-local controls for one appearance.
// Its image is stored separately from the vault.
type TerminalBackground struct {
	Strength           int  `json:"strength,omitempty"`
	AppStrength        int  `json:"appStrength,omitempty"`
	Contain            bool `json:"contain,omitempty"`
	ProtectionDisabled bool `json:"protectionDisabled,omitempty"`
}

func (b TerminalBackground) Normalized() TerminalBackground {
	if b.Strength < 1 || b.Strength > 100 {
		b.Strength = 0
	}
	if b.AppStrength < 1 || b.AppStrength > 100 {
		b.AppStrength = 0
	}
	return b
}

func (b TerminalBackground) ImageStrength() int {
	if strength := b.Normalized().Strength; strength != 0 {
		return strength
	}
	return DefaultTerminalImageStrength
}

func (b TerminalBackground) AppImageStrength() int {
	if strength := b.Normalized().AppStrength; strength != 0 {
		return strength
	}
	return DefaultAppImageStrength
}

type TerminalBackgrounds struct {
	Light    TerminalBackground `json:"light,omitzero"`
	Dark     TerminalBackground `json:"dark,omitzero"`
	WholeApp bool               `json:"wholeApp,omitempty"`
}

func (b *TerminalBackgrounds) For(dark bool) *TerminalBackground {
	if dark {
		return &b.Dark
	}
	return &b.Light
}
