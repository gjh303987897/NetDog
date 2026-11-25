package vnc

import (
	"context"
	"encoding/binary"
	"image"
	"image/draw"
	"io"

	"netdog/internal/transport/remotedesktop"
)

func (c *Client) readUpdate() (resized bool, err error) {
	var header [3]byte
	if _, err := io.ReadFull(c.reader, header[:]); err != nil {
		return false, err
	}
	count := u16(header[1:])
	budget := remotedesktop.MaxPixels * 4
	for range count {
		var wire [12]byte
		if _, err := io.ReadFull(c.reader, wire[:]); err != nil {
			return false, err
		}
		x, y, w, h := u16(wire[:]), u16(wire[2:]), u16(wire[4:]), u16(wire[6:])
		encoding := int32(binary.BigEndian.Uint32(wire[8:]))
		switch encoding {
		case encodingLastRect:
			return resized, nil
		case encodingResize:
			if resized || x != 0 || y != 0 {
				return false, ErrProtocol
			}
			if err := c.resize(w, h); err != nil {
				return false, err
			}
			resized = true
			continue
		}
		r := image.Rect(x, y, x+w, y+h)
		if r.Empty() || !r.In(c.pixels.Rect) || w*h > budget {
			return false, ErrProtocol
		}
		budget -= w * h
		switch encoding {
		case encodingRaw:
			err = c.readRaw(r)
		case encodingCopyRect:
			var source [4]byte
			if _, err = io.ReadFull(c.reader, source[:]); err == nil {
				p := image.Pt(u16(source[:]), u16(source[2:]))
				if !(image.Rectangle{Min: p, Max: p.Add(r.Size())}).In(c.pixels.Rect) {
					return false, ErrProtocol
				}
				draw.Draw(c.pixels, r, c.pixels, p, draw.Src)
			}
		case encodingHextile:
			err = c.readHextile(r)
		case encodingZRLE:
			err = c.readZRLE(r)
		default:
			return false, ErrProtocol
		}
		if err != nil {
			return false, err
		}
	}
	return resized, nil
}

func (c *Client) readRaw(r image.Rectangle) error {
	row := c.row[:4*r.Dx()]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if _, err := io.ReadFull(c.reader, row); err != nil {
			return err
		}
		at := c.pixels.PixOffset(r.Min.X, y)
		out := c.pixels.Pix[at : at+len(row)]
		for i := 0; i < len(row); i += 4 {
			out[i], out[i+1], out[i+2], out[i+3] = row[i+2], row[i+1], row[i], 255
		}
	}
	return nil
}

func (c *Client) fill(r image.Rectangle, bg [4]byte) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		at := c.pixels.PixOffset(r.Min.X, y)
		row := c.pixels.Pix[at : at+4*r.Dx()]
		for i := 0; i < len(row); i += 4 {
			copy(row[i:], bg[:])
		}
	}
}

func readPixel(r io.Reader, condensed bool) ([4]byte, error) {
	var wire [4]byte
	n := 4
	if condensed {
		n = 3
	}
	_, err := io.ReadFull(r, wire[:n])
	return [4]byte{wire[2], wire[1], wire[0], 255}, err
}

func (c *Client) readHextile(r image.Rectangle) error {
	var bg, fg [4]byte
	var hasBG, hasFG bool
	for y := r.Min.Y; y < r.Max.Y; y += 16 {
		for x := r.Min.X; x < r.Max.X; x += 16 {
			tile := image.Rect(x, y, min(x+16, r.Max.X), min(y+16, r.Max.Y))
			var control [1]byte
			if _, err := io.ReadFull(c.reader, control[:]); err != nil {
				return err
			}
			flags := control[0]
			if flags&1 != 0 {
				if err := c.readRaw(tile); err != nil {
					return err
				}
				hasBG, hasFG = false, false
				continue
			}
			if flags & ^byte(31) != 0 || flags&16 != 0 && flags&4 != 0 {
				return ErrProtocol
			}
			if flags&2 != 0 {
				value, err := readPixel(c.reader, false)
				if err != nil {
					return err
				}
				bg, hasBG = value, true
			}
			if !hasBG {
				return ErrProtocol
			}
			c.fill(tile, bg)
			if flags&4 != 0 {
				value, err := readPixel(c.reader, false)
				if err != nil {
					return err
				}
				fg, hasFG = value, true
			}
			if flags&8 == 0 {
				continue
			}
			if _, err := io.ReadFull(c.reader, control[:]); err != nil {
				return err
			}
			budget := tile.Dx() * tile.Dy() * 4
			for range int(control[0]) {
				color := fg
				if flags&16 != 0 {
					value, err := readPixel(c.reader, false)
					if err != nil {
						return err
					}
					color = value
				} else if !hasFG {
					return ErrProtocol
				}
				var xywh [2]byte
				if _, err := io.ReadFull(c.reader, xywh[:]); err != nil {
					return err
				}
				sx, sy := x+int(xywh[0]>>4), y+int(xywh[0]&15)
				sub := image.Rect(sx, sy, sx+1+int(xywh[1]>>4), sy+1+int(xywh[1]&15))
				budget -= sub.Dx() * sub.Dy()
				if !sub.In(tile) || budget < 0 {
					return ErrProtocol
				}
				c.fill(sub, color)
			}
			if flags&16 != 0 {
				hasFG = false
			}
		}
	}
	return nil
}

func (c *Client) Send(ctx context.Context, input remotedesktop.Input) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	key := func(symbol uint32, down bool) error {
		if symbol == 0 {
			return nil
		}
		v := [8]byte{4}
		if down {
			v[1] = 1
		}
		binary.BigEndian.PutUint32(v[4:], symbol)
		return c.writeLocked(v[:])
	}
	pointer := func(buttons byte) error {
		v := [6]byte{5, buttons}
		put16(v[2:], max(0, min(65535, input.X)))
		put16(v[4:], max(0, min(65535, input.Y)))
		return c.writeLocked(v[:])
	}
	switch input.Kind {
	case remotedesktop.Key:
		return key(input.Keysym, input.Down)
	case remotedesktop.Text:
		for _, char := range input.Text {
			sym := uint32(char)
			switch char {
			case '\n', '\r':
				sym = 0xff0d
			case '\t':
				sym = 0xff09
			default:
				if sym < 32 || sym == 127 {
					continue
				}
				if sym > 255 {
					sym |= 0x01000000
				}
			}
			if err := key(sym, true); err != nil {
				return err
			}
			if err := key(sym, false); err != nil {
				return err
			}
		}
	case remotedesktop.Click:
		if input.Button < 0 || input.Button > 2 {
			return nil
		}
		bit := [3]byte{1, 4, 2}[input.Button]
		if input.Down {
			c.buttons |= bit
		} else {
			c.buttons &^= bit
		}
		return pointer(c.buttons)
	case remotedesktop.Move:
		return pointer(c.buttons)
	case remotedesktop.Scroll:
		if input.Wheel != 0 {
			bit := byte(8)
			if input.Wheel > 0 {
				bit = 16
			}
			if err := pointer(c.buttons | bit); err != nil {
				return err
			}
			return pointer(c.buttons)
		}
	}
	return nil
}
