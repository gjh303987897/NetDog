// Package i18n contains the embedded application translations. English source
// messages are also keys, so an unknown message always remains readable.
package i18n

import (
	"embed"
	"fmt"
	"io/fs"

	mygoi18n "github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
)

//go:embed locales/*.json
var files embed.FS

var catalog = loadCatalog()

func loadCatalog() *mygoi18n.Catalog {
	// Sub exposes the BCP 47 filenames at the catalog root.
	root, err := fs.Sub(files, "locales")
	if err != nil {
		panic(err)
	}
	c, err := mygoi18n.NewCatalog(root, "en")
	if err != nil {
		panic(err)
	}
	mygoi18n.Register(c)
	return c
}

// Tr translates a source message and formats its printf arguments. Only host
// messages belong here; never pass user text, terminal output or plugin content.
func Tr(locale, source string, args ...any) string {
	text := catalog.Format(locale, source, nil)
	if len(args) != 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

// Message keeps a status untranslated until display, so changing language also
// updates messages produced before the change.
type Message struct {
	Source string
	Args   []any
}

func M(source string, args ...any) Message {
	return Message{Source: source, Args: args}
}

func (m Message) Text(locale string) string {
	return Tr(locale, m.Source, m.Args...)
}

func (m Message) Empty() bool { return m.Source == "" }
