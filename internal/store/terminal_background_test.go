package store

import (
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/domain"
)

func TestTerminalBackgroundImportRecognizesWebPWithJPEGExtension(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvDIABAAfQpXrUsv+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "wallpaper.jpg")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	img, err := ReadTerminalBackgroundImage(path)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Size() != image.Pt(13, 7) || color.NRGBAModel.Convert(img.At(0, 0)) != (color.NRGBA{R: 30, G: 75, B: 150, A: 255}) {
		t.Fatalf("unexpected WebP result: %v, %v", img.Bounds(), img.At(0, 0))
	}
}

func TestTerminalBackgroundsPersistAndResetIndependently(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	save := func(dark bool, c color.NRGBA) {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		img.SetNRGBA(0, 0, c)
		if err := s.SaveTerminalBackground(dark, img); err != nil {
			t.Fatal(err)
		}
	}
	light, dark := color.NRGBA{R: 220, A: 255}, color.NRGBA{B: 90, A: 255}
	save(false, light)
	save(true, dark)
	settings := domain.DefaultSettings()
	settings.TerminalBackgrounds.WholeApp = true
	settings.TerminalBackgrounds.Light.Strength = 25
	settings.TerminalBackgrounds.Dark = domain.TerminalBackground{Strength: 44, AppStrength: 36, Contain: true, ProtectionDisabled: true}
	if err := s.Save(State{Settings: settings}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.Load()
	if err != nil || !found || loaded.Settings.TerminalBackgrounds != settings.TerminalBackgrounds {
		t.Fatalf("options after reopening: %+v, %v, %v", loaded.Settings.TerminalBackgrounds, found, err)
	}
	check := func(isDark bool, want color.NRGBA) {
		t.Helper()
		img, err := s.LoadTerminalBackground(isDark)
		if err != nil || img == nil || color.NRGBAModel.Convert(img.At(0, 0)) != want {
			t.Fatalf("image in dark=%v: %v, %v", isDark, img, err)
		}
	}
	check(false, light)
	check(true, dark)
	if err := s.SaveTerminalBackground(false, nil); err != nil {
		t.Fatal(err)
	}
	if img, err := s.LoadTerminalBackground(false); img != nil || err != nil {
		t.Fatalf("cleared light background: %v, %v", img, err)
	}
	check(true, dark)
}

func TestTerminalBackgroundImportValidatesAndResizes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallpaper.data")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 3200, 800))
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	decoded, err := ReadTerminalBackgroundImage(path)
	if err != nil || decoded.Bounds().Size() != image.Pt(1600, 400) {
		t.Fatalf("expected a scaled image: %v, %v", decoded, err)
	}
	if err := os.WriteFile(path, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTerminalBackgroundImage(path); err != ErrTerminalBackgroundImage {
		t.Fatalf("invalid image: %v", err)
	}
}
