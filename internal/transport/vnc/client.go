// Package vnc implements the RFB client used for TCP and Proxmox consoles.
package vnc

import (
	"bufio"
	"context"
	"crypto/des"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"math/bits"
	"strings"
	"sync"
	"time"

	"netdog/internal/transport/remotedesktop"
)

const (
	encodingRaw      = 0
	encodingCopyRect = 1
	encodingHextile  = 5
	encodingLastRect = -224
	encodingResize   = -223
	maxString        = 1 << 20
)

var (
	ErrAuthentication = errors.New("The VNC server rejected the password.")
	ErrPassword       = errors.New("This VNC server requires a password.")
	ErrSecurity       = errors.New("The VNC server does not offer a supported security type.")
	ErrProtocol       = errors.New("The VNC server sent an unsupported or invalid response.")
)

// Client reads frames on one goroutine. Writes for frame requests and user
// input share a lock, as some transports require one writer at a time.
// Close may run concurrently with either.
type Client struct {
	stream  io.ReadWriteCloser
	reader  io.Reader
	pixels  *image.RGBA
	row     []byte
	zrle    zrleDecoder
	writeMu sync.Mutex
	buttons byte
}

// Open takes ownership of stream, including on error. The context only bounds
// the handshake. Run takes a separate context for the lifetime of the session.
func Open(ctx context.Context, stream io.ReadWriteCloser, password string) (*Client, error) {
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	client := &Client{stream: stream, reader: stream}
	err := client.handshake(password)
	stop()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	return client, nil
}

func (c *Client) Close() error { return c.stream.Close() }

func (c *Client) handshake(password string) error {
	var version [12]byte
	if _, err := io.ReadFull(c.reader, version[:]); err != nil {
		return err
	}
	var minor byte
	switch v := string(version[:]); v {
	case "RFB 003.008\n":
		minor = '8'
	case "RFB 003.007\n":
		minor = '7'
	default:
		if !strings.HasPrefix(v, "RFB 003.") || v[11] != '\n' || strings.Trim(v[8:11], "0123456789") != "" || v[8:11] < "003" {
			return ErrProtocol
		}
		minor = '3'
	}
	if err := c.write([]byte{'R', 'F', 'B', ' ', '0', '0', '3', '.', '0', '0', minor, '\n'}); err != nil {
		return err
	}
	if err := c.authenticate(minor, password); err != nil {
		return err
	}
	if err := c.write([]byte{1}); err != nil { // shared session
		return err
	}
	var init [24]byte
	if _, err := io.ReadFull(c.reader, init[:]); err != nil {
		return err
	}
	if err := c.resize(u16(init[:]), u16(init[2:])); err != nil {
		return err
	}
	if err := c.discard(binary.BigEndian.Uint32(init[20:])); err != nil { // server name
		return err
	}
	// 32-bit little endian true color. The wire bytes per pixel are B, G, R, pad.
	pixelFormat := []byte{0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0}
	if err := c.write(pixelFormat); err != nil {
		return err
	}
	encodings := []int32{encodingCopyRect, encodingZRLE, encodingHextile, encodingRaw, encodingResize, encodingLastRect}
	request := make([]byte, 4+len(encodings)*4)
	request[0], request[3] = 2, byte(len(encodings))
	for index, encoding := range encodings {
		binary.BigEndian.PutUint32(request[4+index*4:], uint32(encoding))
	}
	return c.write(request)
}

func (c *Client) authenticate(minor byte, password string) error {
	var security byte
	if minor == '3' {
		var raw [4]byte
		if _, err := io.ReadFull(c.reader, raw[:]); err != nil {
			return err
		}
		if raw[0] != 0 || raw[1] != 0 || raw[2] != 0 {
			return ErrSecurity
		}
		security = raw[3]
	} else {
		var raw [255]byte
		if _, err := io.ReadFull(c.reader, raw[:1]); err != nil {
			return err
		}
		count := int(raw[0])
		if count == 0 {
			return ErrSecurity
		}
		if _, err := io.ReadFull(c.reader, raw[:count]); err != nil {
			return err
		}
		var none, auth bool
		for _, offered := range raw[:count] {
			none = none || offered == 1
			auth = auth || offered == 2
		}
		switch {
		case auth && password != "":
			security = 2
		case none && password == "":
			security = 1
		case auth:
			return ErrPassword
		default:
			return ErrSecurity
		}
		if err := c.write([]byte{security}); err != nil {
			return err
		}
	}
	switch security {
	case 1:
		if password != "" {
			return ErrSecurity
		}
		if minor != '8' {
			return nil
		}
	case 2:
		if password == "" {
			return ErrPassword
		}
		var challenge [16]byte
		if _, err := io.ReadFull(c.reader, challenge[:]); err != nil {
			return err
		}
		// RFB VNC authentication uses only the first 8 password bytes. Reverse
		// the bits in each byte before using the legacy DES challenge response.
		var key [8]byte
		copy(key[:], password)
		for i := range key {
			key[i] = bits.Reverse8(key[i])
		}
		cipher, err := des.NewCipher(key[:])
		clear(key[:])
		if err != nil {
			return ErrAuthentication
		}
		cipher.Encrypt(challenge[:8], challenge[:8])
		cipher.Encrypt(challenge[8:], challenge[8:])
		if err := c.write(challenge[:]); err != nil {
			return err
		}
	default:
		return ErrSecurity
	}
	var status [4]byte
	if _, err := io.ReadFull(c.reader, status[:]); err != nil {
		return err
	}
	if binary.BigEndian.Uint32(status[:]) != 0 {
		return ErrAuthentication
	}
	return nil
}

func (c *Client) resize(w, h int) error {
	if !remotedesktop.ValidSize(w, h) {
		return remotedesktop.ErrSize
	}
	c.pixels = image.NewRGBA(image.Rect(0, 0, w, h))
	for offset := 3; offset < len(c.pixels.Pix); offset += 4 {
		c.pixels.Pix[offset] = 255
	}
	c.row = make([]byte, w*4)
	return nil
}

func (c *Client) discard(n uint32) error {
	if n > maxString {
		return ErrProtocol
	}
	_, err := io.CopyN(io.Discard, c.reader, int64(n))
	return err
}

func (c *Client) write(data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.writeLocked(data)
}

func (c *Client) writeLocked(data []byte) error {
	n, err := c.stream.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

func u16(b []byte) int      { return int(binary.BigEndian.Uint16(b)) }
func put16(b []byte, n int) { binary.BigEndian.PutUint16(b, uint16(n)) }

func (c *Client) requestUpdate(incremental bool) error {
	request := [10]byte{3}
	if incremental {
		request[1] = 1
	}
	put16(request[6:], c.pixels.Rect.Dx())
	put16(request[8:], c.pixels.Rect.Dy())
	return c.write(request[:])
}

func (c *Client) Run(ctx context.Context, publish func(*image.RGBA)) error {
	interrupt := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer interrupt()
	if err := c.requestUpdate(false); err != nil {
		return err
	}
	const interval = time.Second / 30
	reader := bufio.NewReaderSize(c.stream, 32<<10)
	c.reader = reader
	for {
		var kind [1]byte
		if _, err := io.ReadFull(c.reader, kind[:]); err != nil {
			return err
		}
		switch kind[0] {
		case 0:
			start := time.Now()
			resized, err := c.readUpdate()
			if err != nil {
				return err
			}
			frame := image.NewRGBA(c.pixels.Rect)
			copy(frame.Pix, c.pixels.Pix)
			publish(frame)
			// One outstanding request keeps framebuffer work bounded. An
			// incremental request can remain pending on an idle desktop.
			if delay := interval - time.Since(start); delay > 0 {
				select {
				case <-time.After(delay):
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if err := c.requestUpdate(!resized); err != nil {
				return err
			}
		case 1:
			var header [5]byte
			if _, err := io.ReadFull(c.reader, header[:]); err != nil {
				return err
			}
			if err := c.discard(uint32(u16(header[3:])) * 6); err != nil {
				return err
			}
		case 2: // Bell
		case 3: // ServerCutText. Do not change the local clipboard.
			var header [7]byte
			if _, err := io.ReadFull(c.reader, header[:]); err != nil {
				return err
			}
			if err := c.discard(binary.BigEndian.Uint32(header[3:])); err != nil {
				return err
			}
		default:
			return ErrProtocol
		}
	}
}
