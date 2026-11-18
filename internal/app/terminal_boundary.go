package app

// desktopTerminal is implemented by MyGo's Ghostty terminal on desktop.
// Android builds do not link the desktop plugin or its native libraries.
type desktopTerminal interface {
	Close() error
	Dir() string
	Done() <-chan struct{}
	History() []byte
	Send([]byte)
	Size() (int, int)
	Text() string
}
