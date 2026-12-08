package store

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	terminalBackgroundInputLimit  = 32 << 20
	terminalBackgroundPixelLimit  = 40_000_000
	terminalBackgroundMaxSide     = 1600
	terminalBackgroundStoredLimit = 12 << 20
)

var ErrTerminalBackgroundImage = errors.New("Choose a PNG, JPEG, WebP, GIF, BMP or TIFF image up to 32 MB and 40 megapixels.")

func terminalBackgroundFormat(format string) bool {
	switch format {
	case "png", "jpeg", "webp", "gif", "bmp", "tiff":
		return true
	}
	return false
}

// ReadTerminalBackgroundImage validates before decoding and downsizes a selected file.
func ReadTerminalBackgroundImage(path string) (image.Image, error) {
	return readTerminalBackground(path, terminalBackgroundInputLimit, terminalBackgroundPixelLimit)
}

func readTerminalBackground(path string, byteLimit, pixelLimit int) (image.Image, error) {
	// Reject directories and special files before reading.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(byteLimit) {
		return nil, ErrTerminalBackgroundImage
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(byteLimit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > byteLimit {
		return nil, ErrTerminalBackgroundImage
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !terminalBackgroundFormat(format) || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > pixelLimit/cfg.Height {
		return nil, ErrTerminalBackgroundImage
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrTerminalBackgroundImage
	}
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	if width <= 0 || height <= 0 || width > pixelLimit/height {
		return nil, ErrTerminalBackgroundImage
	}
	if longest := max(width, height); longest > terminalBackgroundMaxSide {
		w, h := max(1, width*terminalBackgroundMaxSide/longest), max(1, height*terminalBackgroundMaxSide/longest)
		scaled := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), img, b, draw.Src, nil)
		return scaled, nil
	}
	return img, nil
}

func (s *Store) terminalBackgroundPath(dark bool) string {
	name := "terminal-background-light.png"
	if dark {
		name = "terminal-background-dark.png"
	}
	return filepath.Join(filepath.Dir(s.path), name)
}

func (s *Store) LoadTerminalBackground(dark bool) (image.Image, error) {
	img, err := readTerminalBackground(s.terminalBackgroundPath(dark), terminalBackgroundStoredLimit, terminalBackgroundMaxSide*terminalBackgroundMaxSide)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return img, err
}

// SaveTerminalBackground replaces one appearance's image after a successful encode.
// A nil image restores the default solid background.
func (s *Store) SaveTerminalBackground(dark bool, img image.Image) error {
	path := s.terminalBackgroundPath(dark)
	if img == nil {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	bounds := img.Bounds()
	if bounds.Empty() || max(bounds.Dx(), bounds.Dy()) > terminalBackgroundMaxSide {
		return ErrTerminalBackgroundImage
	}
	// Limit the persisted image to eight bits per channel, including when the
	// selected PNG is a 16-bit image.
	pixels := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(pixels, pixels.Bounds(), img, bounds.Min, draw.Src)
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, pixels); err != nil {
		return err
	}
	return replacePrivateFile(path, buf.Bytes())
}
