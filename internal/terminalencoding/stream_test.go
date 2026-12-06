package terminalencoding

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"netdog/internal/domain"
)

func TestTerminalEncodingPreservesSplitCharactersAndControls(t *testing.T) {
	for _, tc := range []struct {
		mode domain.TerminalEncoding
		text string
		wire string
	}{
		{domain.TerminalUTF8, "中文", "中文"},
		{domain.TerminalGB18030, "😀", "\x94\x39\xfc\x36"},
		{domain.TerminalGBK, "中文", "\xd6\xd0\xce\xc4"},
		{domain.TerminalBig5, "中文", "\xa4\xa4\xa4\xe5"},
		{domain.TerminalShiftJIS, "日本", "\x93\xfa\x96\x7b"},
		{domain.TerminalEUCKR, "한글", "\xc7\xd1\xb1\xdb"},
		{domain.TerminalWindows1252, "café €", "caf\xe9 \x80"},
	} {
		t.Run(tc.mode.Label(), func(t *testing.T) {
			const prefix = "\x1b[200~\x1b[31m"
			const suffix = "\x1b[0m\x1b[201~\r\n\x03"
			text, wire := prefix+tc.text+suffix, prefix+tc.wire+suffix
			var selection Selection
			selection.Set(tc.mode)
			var sink bytes.Buffer
			reader, writer := selection.Wrap(iotest.OneByteReader(strings.NewReader(wire)), &sink)
			var decoded bytes.Buffer
			if _, err := io.CopyBuffer(&decoded, reader, make([]byte, 1)); err != nil || decoded.String() != text {
				t.Fatalf("decoded = %q, want %q (error %v)", decoded.String(), text, err)
			}
			for i := range len(text) {
				if n, err := io.WriteString(writer, text[i:i+1]); err != nil || n != 1 {
					t.Fatalf("write %d = %d, %v", i, n, err)
				}
			}
			if sink.String() != wire {
				t.Fatalf("encoded = %q, want %q", sink.String(), wire)
			}
		})
	}
}

func TestTerminalEncodingSwitchDiscardsPartialCharacter(t *testing.T) {
	var selection Selection
	selection.Set(domain.TerminalGB18030)
	source := iotest.OneByteReader(strings.NewReader("\x94\xe9"))
	var calls int
	read := readerFunc(func(p []byte) (int, error) {
		calls++
		if calls == 2 {
			selection.Set(domain.TerminalWindows1252)
		}
		return source.Read(p)
	})
	var sink bytes.Buffer
	reader, writer := selection.Wrap(read, &sink)
	// The first byte of an unfinished UTF-8 input rune is queued.
	if _, err := io.WriteString(writer, "\xe4"); err != nil {
		t.Fatal(err)
	}
	if output, err := io.ReadAll(reader); err != nil || string(output) != "é" {
		t.Fatalf("decoded after switching = %q, %v", output, err)
	}
	if _, err := io.WriteString(writer, "é😀!\x1b[A"); err != nil || sink.String() != "\xe9?!\x1b[A" {
		t.Fatalf("input after switching = %q, %v", sink.String(), err)
	}
	selection.Set(domain.TerminalUTF8)
	if _, err := io.WriteString(writer, "中文"); err != nil || !strings.HasSuffix(sink.String(), "中文") {
		t.Fatalf("UTF-8 input = %q, %v", sink.String(), err)
	}
}

func TestTerminalEncodingFlushesTruncatedOutput(t *testing.T) {
	var selection Selection
	selection.Set(domain.TerminalGBK)
	for _, source := range []io.Reader{
		strings.NewReader("\xd6"),
		iotest.DataErrReader(strings.NewReader("\xd6")),
	} {
		reader, _ := selection.Wrap(source, io.Discard)
		if output, err := io.ReadAll(reader); err != nil || string(output) != "�" {
			t.Fatalf("end of partial character = %q, %v", output, err)
		}
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }
