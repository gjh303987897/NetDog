// Package terminalencoding converts between PTY bytes and the terminal's UTF-8.
package terminalencoding

import (
	"io"
	"sync/atomic"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"

	"netdog/internal/domain"
)

// Selection can be changed while a PTY is active. Each reader and writer has
// its own transformer, so neither needs to lock the other during I/O.
type Selection struct{ current atomic.Pointer[charset] }

// The pointer also marks a change of encoding, even when switching back to an
// earlier encoding without doing any I/O in between.
type charset struct{ encoding.Encoding }

func (s *Selection) Set(value domain.TerminalEncoding) {
	var enc encoding.Encoding
	switch value {
	case domain.TerminalGB18030:
		enc = simplifiedchinese.GB18030
	case domain.TerminalGBK:
		enc = simplifiedchinese.GBK
	case domain.TerminalBig5:
		enc = traditionalchinese.Big5
	case domain.TerminalShiftJIS:
		enc = japanese.ShiftJIS
	case domain.TerminalEUCKR:
		enc = korean.EUCKR
	case domain.TerminalWindows1252:
		enc = charmap.Windows1252
	}
	if enc == nil {
		s.current.Store(nil)
	} else {
		s.current.Store(&charset{enc})
	}
}

func (s *Selection) Wrap(r io.Reader, w io.Writer) (io.Reader, io.Writer) {
	return &reader{source: r, selection: s}, &writer{sink: w, selection: s}
}

type conversion struct {
	charset *charset
	codec   transform.Transformer
	tail    []byte
	buffer  []byte
}

func (c *conversion) convert(enc *charset, p []byte, encode, eof bool) []byte {
	if enc != c.charset {
		// Never join a partial character from before the switch to bytes
		// read or typed in the new encoding.
		c.charset, c.tail, c.codec = enc, c.tail[:0], nil
		if enc != nil {
			if encode {
				c.codec = enc.NewEncoder()
			} else {
				c.codec = enc.NewDecoder()
			}
		}
	}
	if c.codec == nil {
		return p
	}
	if len(c.tail) > 0 {
		p = append(c.tail, p...)
		c.tail = c.tail[:0]
	}
	// These encodings are stateless. Four output bytes per input byte is
	// enough for UTF-8, including replacement characters and Big5 pairs.
	size := len(p) * utf8.UTFMax
	if cap(c.buffer) < size {
		c.buffer = make([]byte, size)
	}
	out := c.buffer[:size]
	total := 0
	for len(p) > 0 {
		n, consumed, err := c.codec.Transform(out[total:], p, eof)
		total += n
		p = p[consumed:]
		switch err {
		case nil:
			return out[:total]
		case transform.ErrShortSrc:
			c.tail = append(c.tail, p...)
			return out[:total]
		default:
			if encode {
				// x/text's standard replacement can be SUB (Ctrl+Z).
				// Use a printable question mark when a rune has no mapping.
				_, width := utf8.DecodeRune(p)
				p = p[width:]
				out[total] = '?'
				total++
			} else {
				p = p[1:]
				total += utf8.EncodeRune(out[total:], utf8.RuneError)
			}
		}
	}
	return out[:total]
}

type reader struct {
	source    io.Reader
	selection *Selection
	conversion
	pending []byte
	err     error
}

func (r *reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if len(r.pending) > 0 {
			n := copy(p, r.pending)
			r.pending = r.pending[n:]
			return n, nil
		}
		if r.err != nil {
			return 0, r.err
		}
		n, err := r.source.Read(p)
		out := r.convert(r.selection.current.Load(), p[:n], false, err != nil)
		r.err = err
		written := copy(p, out)
		if written > 0 {
			r.pending = out[written:]
			return written, nil
		}
		if err == nil && n == 0 {
			return 0, nil
		}
	}
}

type writer struct {
	sink      io.Writer
	selection *Selection
	conversion
}

func (w *writer) Write(p []byte) (int, error) {
	out := w.convert(w.selection.current.Load(), p, true, false)
	if len(out) == 0 {
		return len(p), nil
	}
	n, err := w.sink.Write(out)
	if err == nil && n != len(out) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return 0, err
	}
	return len(p), nil
}
