// Package applepreview exposes the system file viewers and decoders to Netcatty.
package applepreview

import (
	"io"

	"github.com/egoist/mygo/native"
)

// DocumentView displays a PDF inside the file manager on iOS and iPadOS.
//
//mygo:native
type DocumentView interface {
	native.View
	io.Closer
	Load(data []byte, loading string, invalid string, locked string) error
}

// Thumbnail describes the primary HEIF image and its bounded preview bitmap.
type Thumbnail struct {
	PNG      []byte
	Width    int
	Height   int
	TooLarge bool
}

// ImageDecoder is called by the file preview worker, off the UI thread.
//
//mygo:native
type ImageDecoder interface {
	io.Closer
	DecodeHEIF(data []byte, maxPixels int, maxDimension int) (Thumbnail, error)
}
