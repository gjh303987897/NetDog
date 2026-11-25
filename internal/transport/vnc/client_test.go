package vnc

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"net"
	"testing"
	"time"

	"netdog/internal/transport/remotedesktop"
)

func TestVNCIncrementalFrameAndResize(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	wire, peer := net.Pipe()
	defer peer.Close()
	defer wire.Close()
	frames := make(chan *image.RGBA, 3)
	done := make(chan error, 1)
	go func() {
		client, err := Open(ctx, wire, "")
		if err == nil {
			err = client.Run(ctx, func(frame *image.RGBA) { frames <- frame })
		}
		done <- err
	}()
	_ = peer.SetDeadline(time.Now().Add(3 * time.Second))
	read := func(n int) []byte {
		t.Helper()
		b := make([]byte, n)
		if _, err := io.ReadFull(peer, b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(b []byte) {
		t.Helper()
		if _, err := peer.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	write([]byte("RFB 003.008\n"))
	if got := string(read(12)); got != "RFB 003.008\n" {
		t.Fatal(got)
	}
	write([]byte{1, 1})
	if read(1)[0] != 1 {
		t.Fatal("wrong security type")
	}
	write(make([]byte, 4))
	if read(1)[0] != 1 {
		t.Fatal("viewing a desktop must not evict other viewers")
	}
	serverInit := make([]byte, 24)
	put16(serverInit, 2)
	put16(serverInit[2:], 2)
	write(serverInit)
	if format := read(20); format[4] != 32 || format[5] != 24 {
		t.Fatal("wrong pixel format")
	}
	encodings := read(4)
	read(int(encodings[3]) * 4)
	if req := read(10); req[0] != 3 || req[1] != 0 || u16(req[6:]) != 2 {
		t.Fatal("first request must request the entire screen")
	}
	// Two overlapping rectangles. CopyRect moves the top red row below.
	update := []byte{0, 0, 0, 2}
	update = append(update, rectangle(0, 0, 2, 1, encodingRaw)...)
	update = append(update, 3, 2, 1, 0, 6, 5, 4, 0)
	update = append(update, rectangle(0, 1, 2, 1, encodingCopyRect)...)
	update = append(update, 0, 0, 0, 0)
	write(update)
	var first *image.RGBA
	select {
	case first = <-frames:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if got := first.RGBAAt(1, 1); got != (color.RGBA{4, 5, 6, 255}) {
		t.Fatalf("CopyRect result = %v", got)
	}
	if req := read(10); req[1] != 1 {
		t.Fatal("subsequent request must be incremental")
	}
	write(append([]byte{0, 0, 0, 1}, rectangle(0, 0, 3, 2, encodingResize)...))
	select {
	case resized := <-frames:
		if resized.Bounds().Dx() != 3 || first.RGBAAt(1, 1).A != 255 {
			t.Fatal("resize modified a previously published frame")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if req := read(10); req[1] != 0 || u16(req[6:]) != 3 {
		t.Fatal("resizing requires a new full frame")
	}
	cancel()
	<-done
}

func rectangle(x, y, w, h int, encoding int32) []byte {
	var rect [12]byte
	put16(rect[:], x)
	put16(rect[2:], y)
	put16(rect[4:], w)
	put16(rect[6:], h)
	binary.BigEndian.PutUint32(rect[8:], uint32(encoding))
	return rect[:]
}

func TestZRLEUsesSameStreamAcrossRectangles(t *testing.T) {
	var compressed, wire bytes.Buffer
	encoder := zlib.NewWriter(&compressed)
	for _, tile := range [][]byte{{1, 24, 15, 8}, {2, 24, 15, 8, 100, 200, 240, 0x40, 0x80}, {128, 9, 7, 3, 3}} {
		_, _ = encoder.Write(tile)
		if err := encoder.Flush(); err != nil {
			t.Fatal(err)
		}
		_ = binary.Write(&wire, binary.BigEndian, uint32(compressed.Len()))
		wire.Write(compressed.Bytes())
		compressed.Reset()
	}
	c := &Client{reader: &wire}
	if err := c.resize(4, 2); err != nil {
		t.Fatal(err)
	}
	for _, bounds := range []image.Rectangle{image.Rect(0, 0, 2, 2), image.Rect(2, 0, 4, 2), image.Rect(0, 0, 2, 2)} {
		if err := c.readZRLE(bounds); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.pixels.RGBAAt(3, 0); got != (color.RGBA{240, 200, 100, 255}) {
		t.Fatalf("packed palette gave %v", got)
	}
	if got := c.pixels.RGBAAt(1, 1); got != (color.RGBA{3, 7, 9, 255}) {
		t.Fatalf("RLE gave %v", got)
	}
}

func TestVNCRejectsUnauthenticatedDowngradeAndInvalidFrame(t *testing.T) {
	c := &Client{reader: bytes.NewReader([]byte{1, 1})}
	if err := c.authenticate('8', "expected password"); !errors.Is(err, ErrSecurity) {
		t.Fatalf("unexpected authentication result %v", err)
	}
	if err := c.resize(65535, 65535); !errors.Is(err, remotedesktop.ErrSize) {
		t.Fatalf("allocated a frame with impossible dimensions: %v", err)
	}
	_ = c.resize(20, 20)
	c.reader = bytes.NewReader(append([]byte{0, 0, 1}, rectangle(19, 19, 2, 1, encodingRaw)...))
	if _, err := c.readUpdate(); !errors.Is(err, ErrProtocol) {
		t.Fatalf("expected invalid rectangle, got %v", err)
	}
}
