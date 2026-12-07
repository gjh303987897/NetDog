package app

// desktopTerminal is implemented by MyGo's Ghostty terminal on desktop.
// Android builds do not link the MyGo desktop terminal or its native libraries.
type desktopTerminal interface {
	Close() error
	Dir() string
	Done() <-chan struct{}
	History() []byte
	Send([]byte)
	SetFontFamily(string)
	Size() (int, int)
	Text() string
}
