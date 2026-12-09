// Package fonts registers the fonts bundled with NetDog in MyGo.
package fonts

import (
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/*.ttf assets/*.gz
var assets embed.FS

//go:embed assets/Inter-OFL.txt
var InterLicense string

//go:embed assets/JetBrainsMonoNL-OFL.txt
var JetBrainsMonoNLLicense string

//go:embed assets/SarasaFixedSC-OFL.txt
var SarasaFixedSCLicense string

//go:embed assets/NotoSansSC-OFL.txt
var NotoSansSCLicense string

//go:embed assets/Geist-OFL.txt
var GeistLicense string

var inter = sync.OnceValues(func() (string, error) {
	return register("NetDog Inter", "Inter", ".ttf", "Regular", "SemiBold", "Bold", "Italic")
})

var jetBrainsMonoNL = sync.OnceValues(func() (string, error) {
	return register("NetDog JetBrains Mono NL", "JetBrainsMonoNL", ".ttf", "Regular", "Bold", "Italic", "BoldItalic")
})

var sarasaFixedSC = sync.OnceValues(func() (string, error) {
	return register("NetDog Sarasa Fixed SC", "SarasaFixedSC", ".ttf.gz", "Regular", "Bold")
})

var notoSansSC = sync.OnceValues(func() (string, error) {
	return register("NetDog Noto Sans SC", "NotoSansSC", ".otf.gz", "Regular", "Bold")
})

var geistSans = sync.OnceValues(func() (string, error) {
	return register("NetDog Geist Sans", "Geist", ".ttf", "Regular", "SemiBold", "Bold", "Italic", "BoldItalic")
})

var geistMono = sync.OnceValues(func() (string, error) {
	return register("NetDog Geist Mono", "GeistMono", ".ttf", "Regular", "SemiBold", "Bold", "Italic", "BoldItalic")
})

func Inter() (string, error)           { return inter() }
func JetBrainsMonoNL() (string, error) { return jetBrainsMonoNL() }
func SarasaFixedSC() (string, error)   { return sarasaFixedSC() }
func NotoSansSC() (string, error)      { return notoSansSC() }
func GeistSans() (string, error)       { return geistSans() }
func GeistMono() (string, error)       { return geistMono() }

func register(family, filePrefix, extension string, styles ...string) (string, error) {
	// MyGo's Android host maps one Typeface per alias and derives bold and
	// italic from it. Registering more files under that alias replaces it.
	if runtime.GOOS == "android" {
		styles = styles[:1]
	}
	for _, style := range styles {
		path := "assets/" + filePrefix + "-" + style + extension
		data, err := readFont(path)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", path, err)
		}
		if err := ui.RegisterFont(data, family); err != nil {
			return "", fmt.Errorf("register %s: %w", path, err)
		}
	}
	return family, nil
}

func readFont(path string) ([]byte, error) {
	if !strings.HasSuffix(path, ".gz") {
		return assets.ReadFile(path)
	}
	file, err := assets.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}
