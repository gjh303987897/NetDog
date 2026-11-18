// Package iosglass provides UIKit materials for Netcatty's iPhone and iPad navigation.
package iosglass

import (
	"io"

	"github.com/egoist/mygo/native"
)

// Surface supplies a passive backdrop for MyGo controls.
//
//mygo:native
type Surface interface {
	native.View
	io.Closer
	// Configure takes sRGB colors as 0xRRGGBB. A negative tint uses regular glass.
	Configure(background int, tint int)
}
