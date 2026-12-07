// Package fonts registers the fonts bundled with NetDog in MyGo.
package fonts

import (
	"embed"
	"fmt"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/*.ttf
var assets embed.FS

//go:embed assets/Inter-OFL.txt
var InterLicense string

//go:embed assets/JetBrainsMonoNL-OFL.txt
var JetBrainsMonoNLLicense string

const (
	interFamily = "NetDog Inter"
	monoFamily  = "NetDog JetBrains Mono NL"
)

var inter = sync.OnceValues(func() (string, error) {
	return register(interFamily, "Inter", "Regular", "SemiBold", "Bold", "Italic")
})

var jetBrainsMonoNL = sync.OnceValues(func() (string, error) {
	return register(monoFamily, "JetBrainsMonoNL", "Regular", "Bold", "Italic", "BoldItalic")
})

func Inter() (string, error)           { return inter() }
func JetBrainsMonoNL() (string, error) { return jetBrainsMonoNL() }

func register(family, filePrefix string, styles ...string) (string, error) {
	// MyGo's Android host maps one Typeface per alias and derives bold and
	// italic from it. Registering more files under that alias replaces it.
	if runtime.GOOS == "android" {
		styles = styles[:1]
	}
	for _, style := range styles {
		path := "assets/" + filePrefix + "-" + style + ".ttf"
		data, err := assets.ReadFile(path)
		if err != nil {
			return "", err
		}
		if err := ui.RegisterFont(data, family); err != nil {
			return "", fmt.Errorf("register %s: %w", path, err)
		}
	}
	return family, nil
}
