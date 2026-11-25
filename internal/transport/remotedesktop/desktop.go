// Package remotedesktop defines the input and frame contract for desktop viewers.
package remotedesktop

import (
	"context"
	"errors"
	"image"
)

const MaxPixels = 3840 * 2160

var (
	ErrSize       = errors.New("The remote desktop resolution is too large.")
	ErrConnection = errors.New("The remote desktop connection was interrupted.")
)

func ValidSize(width, height int) bool {
	return width > 0 && height > 0 && width <= 8192 && height <= MaxPixels/width
}

type InputKind uint8

const (
	Key InputKind = iota + 1
	Text
	Move
	Click
	Scroll
)

// Key events supply the protocol's logical keysym and physical scancode.
// Button uses 0 for left, 1 for right, 2 for middle. Positive Wheel scrolls down.
type Input struct {
	Kind     InputKind
	Keysym   uint32
	Scancode uint8
	Extended bool
	Down     bool
	Text     string
	X, Y     int
	Button   int
	Wheel    int
}

type Client interface {
	// Run delivers immutable images to publish while reading server updates.
	Run(ctx context.Context, publish func(*image.RGBA)) error
	Send(ctx context.Context, input Input) error
	Close() error
}
