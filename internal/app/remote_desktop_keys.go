package app

import (
	"github.com/egoist/mygo/ui"

	"netdog/internal/transport/remotedesktop"
)

type desktopWireKey struct {
	symbol uint32
	scan   uint8
	ext    bool
}

var desktopKeys = map[ui.KeyCode]desktopWireKey{
	ui.CodeEnter: {0xff0d, 0x1c, false}, ui.CodeEscape: {0xff1b, 1, false},
	ui.CodeBackspace: {0xff08, 0x0e, false}, ui.CodeTab: {0xff09, 0x0f, false},
	ui.CodeSpace: {' ', 0x39, false}, ui.CodeCapsLock: {0xffe5, 0x3a, false},
	ui.CodeInsert: {0xff63, 0x52, true}, ui.CodeDelete: {0xffff, 0x53, true},
	ui.CodeHome: {0xff50, 0x47, true}, ui.CodeEnd: {0xff57, 0x4f, true},
	ui.CodePageUp: {0xff55, 0x49, true}, ui.CodePageDown: {0xff56, 0x51, true},
	ui.CodeArrowLeft: {0xff51, 0x4b, true}, ui.CodeArrowUp: {0xff52, 0x48, true},
	ui.CodeArrowRight: {0xff53, 0x4d, true}, ui.CodeArrowDown: {0xff54, 0x50, true},
	ui.CodePrintScreen: {0xff61, 0x37, true}, ui.CodeScrollLock: {0xff14, 0x46, false},
	ui.CodeControlLeft: {0xffe3, 0x1d, false}, ui.CodeControlRight: {0xffe4, 0x1d, true},
	ui.CodeShiftLeft: {0xffe1, 0x2a, false}, ui.CodeShiftRight: {0xffe2, 0x36, false},
	ui.CodeAltLeft: {0xffe9, 0x38, false}, ui.CodeAltRight: {0xffea, 0x38, true},
	ui.CodeSuperLeft: {0xffeb, 0x5b, true}, ui.CodeSuperRight: {0xffec, 0x5c, true},
	ui.CodeContextMenu: {0xff67, 0x5d, true}, ui.CodePause: {0xff13, 0, false},
	ui.CodeMinus: {'-', 0x0c, false}, ui.CodeEqual: {'=', 0x0d, false},
	ui.CodeBracketLeft: {'[', 0x1a, false}, ui.CodeBracketRight: {']', 0x1b, false},
	ui.CodeBackslash: {'\\', 0x2b, false}, ui.CodeSemicolon: {';', 0x27, false},
	ui.CodeQuote: {'\'', 0x28, false}, ui.CodeBackquote: {'`', 0x29, false},
	ui.CodeComma: {',', 0x33, false}, ui.CodePeriod: {'.', 0x34, false}, ui.CodeSlash: {'/', 0x35, false},
	ui.CodeNumLock: {0xff7f, 0x45, false}, ui.CodeNumpadEnter: {0xff8d, 0x1c, true},
	ui.CodeNumpadDivide: {0xffaf, 0x35, true}, ui.CodeNumpadMultiply: {0xffaa, 0x37, false},
	ui.CodeNumpadSubtract: {0xffad, 0x4a, false}, ui.CodeNumpadAdd: {0xffab, 0x4e, false},
	ui.CodeNumpadDecimal: {0xffae, 0x53, false},
}

var desktopFallbackCodes = map[ui.Key]ui.KeyCode{
	ui.KeyEnter: ui.CodeEnter, ui.KeyEscape: ui.CodeEscape, ui.KeySpace: ui.CodeSpace,
	ui.KeyBackspace: ui.CodeBackspace, ui.KeyTab: ui.CodeTab, ui.KeyDelete: ui.CodeDelete,
	ui.KeyInsert: ui.CodeInsert, ui.KeyHome: ui.CodeHome, ui.KeyEnd: ui.CodeEnd,
	ui.KeyLeft: ui.CodeArrowLeft, ui.KeyRight: ui.CodeArrowRight, ui.KeyUp: ui.CodeArrowUp, ui.KeyDown: ui.CodeArrowDown,
	ui.KeyPageUp: ui.CodePageUp, ui.KeyPageDown: ui.CodePageDown, ui.KeyContextMenu: ui.CodeContextMenu,
	ui.KeyMinus: ui.CodeMinus, ui.KeyEqual: ui.CodeEqual, ui.KeyBracketLeft: ui.CodeBracketLeft,
	ui.KeyBracketRight: ui.CodeBracketRight, ui.KeyBackslash: ui.CodeBackslash, ui.KeySemicolon: ui.CodeSemicolon,
	ui.KeyQuote: ui.CodeQuote, ui.KeyBackquote: ui.CodeBackquote, ui.KeyComma: ui.CodeComma,
	ui.KeyPeriod: ui.CodePeriod, ui.KeySlash: ui.CodeSlash,
}

func desktopPhysicalKey(event ui.InputEvent) remotedesktop.Input {
	code := event.Code
	if code == ui.CodeUnknown {
		key := event.PhysicalKey
		if key == ui.KeyUnknown {
			key = event.Key
		}
		switch {
		case key >= ui.KeyA && key <= ui.KeyZ:
			code = ui.CodeKeyA + ui.KeyCode(key-ui.KeyA)
		case key >= ui.Key1 && key <= ui.Key9:
			code = ui.CodeDigit1 + ui.KeyCode(key-ui.Key1)
		case key == ui.Key0:
			code = ui.CodeDigit0
		case key >= ui.KeyF1 && key <= ui.KeyF12:
			code = ui.CodeF1 + ui.KeyCode(key-ui.KeyF1)
		default:
			code = desktopFallbackCodes[key]
		}
	}
	key := desktopKeys[code]
	switch {
	case code >= ui.CodeKeyA && code <= ui.CodeKeyZ:
		index := code - ui.CodeKeyA
		key.scan = [...]uint8{0x1e, 0x30, 0x2e, 0x20, 0x12, 0x21, 0x22, 0x23, 0x17, 0x24, 0x25, 0x26, 0x32,
			0x31, 0x18, 0x19, 0x10, 0x13, 0x1f, 0x14, 0x16, 0x2f, 0x11, 0x2d, 0x15, 0x2c}[index]
		key.symbol = 'a' + uint32(index)
	case code >= ui.CodeDigit1 && code <= ui.CodeDigit0:
		index := code - ui.CodeDigit1
		key.scan, key.symbol = uint8(2+index), uint32("1234567890"[index])
	case code >= ui.CodeF1 && code <= ui.CodeF12:
		index := code - ui.CodeF1
		key.symbol = uint32(0xffbe + index)
		key.scan = uint8(0x3b + index)
		if index >= 10 {
			key.scan = uint8(0x57 + index - 10)
		}
	case code >= ui.CodeNumpad1 && code <= ui.CodeNumpad0:
		index := code - ui.CodeNumpad1
		key.symbol = uint32(0xffb0 + (index+1)%10)
		key.scan = [...]uint8{0x4f, 0x50, 0x51, 0x4b, 0x4c, 0x4d, 0x47, 0x48, 0x49, 0x52}[index]
	}
	if event.Key >= ui.KeyA && event.Key <= ui.KeyZ && key.symbol >= 'a' && key.symbol <= 'z' {
		key.symbol = uint32('a' + event.Key - ui.KeyA)
	}
	if event.Mods&ui.Shift != 0 {
		switch {
		case key.symbol >= 'a' && key.symbol <= 'z':
			key.symbol -= 'a' - 'A'
		case key.symbol < 127:
			const plain, shifted = "1234567890-=[]\\;',./`", "!@#$%^&*()_+{}|:\"<>?~"
			for i := range len(plain) {
				if key.symbol == uint32(plain[i]) {
					key.symbol = uint32(shifted[i])
					break
				}
			}
		}
	}
	return remotedesktop.Input{Kind: remotedesktop.Key, Keysym: key.symbol, Scancode: key.scan,
		Extended: key.ext, Down: event.Kind == ui.InputKeyDown}
}
