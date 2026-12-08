package domain

const DefaultTerminalImageStrength = 18

// TerminalBackground holds the device-local controls for one appearance.
// Its image is stored separately from the vault.
type TerminalBackground struct {
	Strength           int  `json:"strength,omitempty"`
	Contain            bool `json:"contain,omitempty"`
	ProtectionDisabled bool `json:"protectionDisabled,omitempty"`
}

func (b TerminalBackground) Normalized() TerminalBackground {
	if b.Strength < 1 || b.Strength > 100 {
		b.Strength = 0
	}
	return b
}

func (b TerminalBackground) ImageStrength() int {
	if strength := b.Normalized().Strength; strength != 0 {
		return strength
	}
	return DefaultTerminalImageStrength
}

type TerminalBackgrounds struct {
	Light TerminalBackground `json:"light,omitzero"`
	Dark  TerminalBackground `json:"dark,omitzero"`
}

func (b *TerminalBackgrounds) For(dark bool) *TerminalBackground {
	if dark {
		return &b.Dark
	}
	return &b.Light
}
