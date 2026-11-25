package vnc

import (
	"bufio"
	"compress/zlib"
	"encoding/binary"
	"image"
	"io"
)

const encodingZRLE = 16

// ZRLE uses one zlib stream, sync flushed at each rectangle boundary. Keep
// the stream's decoder and any unread flush bytes across those boundaries.
type zrleDecoder struct {
	segment segmentReader
	stream  *bufio.Reader
}

type segmentReader struct {
	data []byte
	at   int
}

func (r *segmentReader) Read(p []byte) (int, error) {
	if r.at == len(r.data) {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, r.data[r.at:])
	r.at += n
	return n, nil
}

func (r *segmentReader) ReadByte() (byte, error) {
	if r.at == len(r.data) {
		return 0, io.ErrUnexpectedEOF
	}
	b := r.data[r.at]
	r.at++
	return b, nil
}

func (c *Client) readZRLE(rect image.Rectangle) error {
	var size [4]byte
	if _, err := io.ReadFull(c.reader, size[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(size[:])
	segment := &c.zrle.segment
	left := len(segment.data) - segment.at
	// Allow per-tile overhead and compression expansion for small updates.
	if n == 0 || uint64(n) > uint64(rect.Dx()*rect.Dy())*5+4096 || left > 16 {
		return ErrProtocol
	}
	data := make([]byte, left+int(n))
	copy(data, segment.data[segment.at:])
	if _, err := io.ReadFull(c.reader, data[left:]); err != nil {
		return err
	}
	segment.data, segment.at = data, 0
	if c.zrle.stream == nil {
		stream, err := zlib.NewReader(segment)
		if err != nil {
			return ErrProtocol
		}
		c.zrle.stream = bufio.NewReaderSize(stream, 4096)
	}
	for y := rect.Min.Y; y < rect.Max.Y; y += 64 {
		for x := rect.Min.X; x < rect.Max.X; x += 64 {
			tile := image.Rect(x, y, min(x+64, rect.Max.X), min(y+64, rect.Max.Y))
			if err := c.readZRLETile(c.zrle.stream, tile); err != nil {
				return ErrProtocol
			}
		}
	}
	if c.zrle.stream.Buffered() != 0 {
		return ErrProtocol
	}
	return nil
}

func (c *Client) readZRLETile(r *bufio.Reader, tile image.Rectangle) error {
	kind, err := r.ReadByte()
	if err != nil {
		return err
	}
	w, h := tile.Dx(), tile.Dy()
	set := func(i int, color [4]byte) {
		offset := c.pixels.PixOffset(tile.Min.X+i%w, tile.Min.Y+i/w)
		copy(c.pixels.Pix[offset:offset+4], color[:])
	}
	if kind == 0 {
		var row [64 * 3]byte
		for y := range h {
			if _, err := io.ReadFull(r, row[:w*3]); err != nil {
				return err
			}
			for x := range w {
				set(y*w+x, [4]byte{row[3*x+2], row[3*x+1], row[3*x], 255})
			}
		}
		return nil
	}
	var palette [127][4]byte
	colors := int(kind & 127)
	if (kind < 128 && colors > 16) || kind == 129 {
		return ErrProtocol
	}
	for i := range colors {
		pixel, err := readPixel(r, true)
		if err != nil {
			return err
		}
		palette[i] = pixel
	}
	if kind == 1 {
		c.fill(tile, palette[0])
		return nil
	}
	if kind < 128 {
		packing := 1
		if kind > 4 {
			packing = 4
		} else if kind > 2 {
			packing = 2
		}
		mask := byte(1<<packing) - 1
		var row [32]byte
		for y := range h {
			if _, err := io.ReadFull(r, row[:(w*packing+7)/8]); err != nil {
				return err
			}
			for x := range w {
				bit := x * packing
				p := int(row[bit/8] >> (8 - packing - bit%8) & mask)
				if p >= colors {
					return ErrProtocol
				}
				set(y*w+x, palette[p])
			}
		}
		return nil
	}
	for written := 0; written < w*h; {
		var color [4]byte
		run := true
		if colors == 0 {
			color, err = readPixel(r, true)
		} else {
			var index byte
			index, err = r.ReadByte()
			if int(index&127) >= colors {
				return ErrProtocol
			}
			color, run = palette[index&127], index&128 != 0
		}
		if err != nil {
			return err
		}
		n := 1
		if run {
			for {
				extra, err := r.ReadByte()
				if err != nil {
					return err
				}
				n += int(extra)
				if n > w*h-written {
					return ErrProtocol
				}
				if extra != 255 {
					break
				}
			}
		}
		for range n {
			set(written, color)
			written++
		}
	}
	return nil
}
