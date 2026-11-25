// Package rdp adapts the Go RDP protocol library to NetDog's native viewer.
package rdp

import (
	"context"
	"crypto/tls"
	"errors"
	"image"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	protocol "github.com/hq0101/rdp-go"
	"github.com/hq0101/rdp-go/gcc"
	"github.com/hq0101/rdp-go/graphics"
	"github.com/hq0101/rdp-go/mcs"
	"github.com/hq0101/rdp-go/pdu"

	"netdog/internal/transport/remotedesktop"
)

var (
	ErrConnect = errors.New("RDP login failed. Check the address, credentials, and that the server allows NLA.")
	ErrTrust   = errors.New("Could not verify the RDP server certificate. Check the server name or its SHA-256 fingerprint.")
	ErrSession = errors.New("The RDP server could not start a compatible desktop session.")
	ErrDisplay = errors.New("The RDP server sent an unsupported desktop update.")
)

type Client struct{ session *protocol.Session }

func Open(ctx context.Context, address, user, domain, password, fingerprint string) (*Client, error) {
	if user == "" {
		return nil, ErrConnect
	}
	credentials := protocol.Credentials{Username: user, Domain: domain, Password: password}
	options := protocol.Options{
		CertificateSHA256: fingerprint,
		HandshakeTimeout:  20 * time.Second,
		BulkCompression:   true,
		DrawingOrders:     true,
		ExtendedOrders:    true,
	}
	settings := gcc.ClientSettings{Width: 1280, Height: 800, ColorDepth: 32}
	session, err := protocol.DialSession(ctx, address, credentials, options, settings)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return &Client{session}, nil
}

// Test authenticates without requesting a graphical Windows logon session.
func Test(ctx context.Context, address, user, domain, password, fingerprint string) error {
	conn, err := protocol.DialNLA(ctx, address, protocol.Credentials{
		Username: user, Domain: domain, Password: password,
	}, protocol.Options{CertificateSHA256: fingerprint, HandshakeTimeout: 20 * time.Second})
	if err != nil {
		return connectError(ctx, err)
	}
	return conn.Close()
}

func connectError(ctx context.Context, err error) error {
	var certErr *tls.CertificateVerificationError
	var networkError net.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &certErr), strings.Contains(err.Error(), "rdp: server certificate SHA-256 fingerprint mismatch"),
		strings.Contains(err.Error(), "rdp: pinned server certificate is outside its validity period"):
		return ErrTrust
	case errors.Is(err, mcs.ErrInvalid):
		return ErrSession
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return remotedesktop.ErrConnection
	case errors.As(err, &networkError), errors.Is(err, context.DeadlineExceeded):
		return remotedesktop.ErrConnection
	case errors.Is(err, protocol.ErrActivation):
		return ErrSession
	default:
		return ErrConnect
	}
}

func (c *Client) Close() error { return c.session.Close() }

// Run owns server events. A display tick copies only the most recent dirty
// frame, even when the server sends several small updates between ticks.
func (c *Client) Run(ctx context.Context, publish func(*image.RGBA)) error {
	var mu sync.Mutex
	frame, err := newDisplay(c.session.Info())
	if err != nil {
		return err
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(time.Second / 30)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				mu.Lock()
				snapshot := frame.snapshot()
				mu.Unlock()
				if snapshot != nil {
					publish(snapshot)
				}
			}
		}
	}()
	defer func() {
		close(done)
		<-stopped
	}()
	for {
		event, err := c.session.ReadEvent(ctx)
		if err != nil {
			var networkError net.Error
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &networkError) {
				return remotedesktop.ErrConnection
			}
			var redirect *protocol.RedirectionError
			if errors.As(err, &redirect) && redirect.Request != nil {
				redirect.Request.Clear()
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrDisplay
		}
		mu.Lock()
		err = frame.apply(event)
		mu.Unlock()
		if err != nil {
			return err
		}
	}
}

type display struct {
	pixels *graphics.Framebuffer
	dirty  bool
}

func newDisplay(info protocol.SessionInfo) (*display, error) {
	width, height := int(info.Width), int(info.Height)
	if !remotedesktop.ValidSize(width, height) {
		return nil, remotedesktop.ErrSize
	}
	pixels, err := graphics.NewFramebuffer(width, height)
	if err != nil {
		return nil, ErrDisplay
	}
	d := &display{pixels: pixels}
	d.configure(info)
	return d, nil
}

func (d *display) configure(info protocol.SessionInfo) {
	d.pixels.AllowNSCodec = info.NSCodec
	d.pixels.AllowBitmapCacheV3 = info.BitmapCacheV3
	d.pixels.AllowBrushCache = info.BrushCache
	d.pixels.AllowOffscreen = info.OffscreenCache
	d.pixels.OffscreenDepth = info.BitsPerPixel
	d.pixels.AllowExtendedOrders = info.ExtendedOrders
	d.pixels.AllowShapeOrders = info.ShapeOrders
	d.pixels.AllowGlyphCache = info.GlyphCache
	d.pixels.AllowGlyphCacheV2 = info.GlyphCacheV2
}

func (d *display) apply(event protocol.Event) error {
	var dirty []image.Rectangle
	var err error
	switch {
	case event.Kind == protocol.EventActivated:
		width, height := int(event.Info.Width), int(event.Info.Height)
		if !remotedesktop.ValidSize(width, height) {
			return remotedesktop.ErrSize
		}
		if d.pixels.Resize(width, height) != nil {
			return ErrDisplay
		}
		d.configure(event.Info)
		d.dirty = true
	case event.Kind == protocol.EventData && event.DataType == pdu.Update:
		dirty, err = d.pixels.Apply(event.Payload)
	}
	if err != nil {
		return ErrDisplay
	}
	d.dirty = d.dirty || len(dirty) > 0
	return nil
}

func (d *display) snapshot() *image.RGBA {
	if !d.dirty {
		return nil
	}
	d.dirty = false
	return d.pixels.Snapshot()
}

func (c *Client) Send(ctx context.Context, in remotedesktop.Input) error {
	var err error
	info := c.session.Info()
	if !info.Active || info.Width == 0 || info.Height == 0 {
		return nil
	}
	x, y := uint16(max(0, min(int(info.Width)-1, in.X))), uint16(max(0, min(int(info.Height)-1, in.Y)))
	switch in.Kind {
	case remotedesktop.Key:
		if in.Scancode != 0 {
			err = c.session.SendKey(ctx, in.Scancode, in.Down, in.Extended)
		}
	case remotedesktop.Text:
		if info.UnicodeInput {
			err = sendText(ctx, in.Text, c.session.SendText)
		}
	case remotedesktop.Move:
		err = c.session.MovePointer(ctx, x, y)
	case remotedesktop.Click:
		if in.Button >= 0 && in.Button < 3 {
			err = c.session.SendMouseButton(ctx, protocol.MouseButton(in.Button+1), in.Down, x, y)
		}
	case remotedesktop.Scroll:
		if in.Wheel != 0 {
			if err = c.session.MovePointer(ctx, x, y); err == nil {
				err = c.session.Scroll(ctx, int16(-120*max(-2, min(2, in.Wheel))))
			}
		}
	}
	if errors.Is(err, protocol.ErrDeactivated) {
		return nil
	}
	return err
}

// The wire sends at most MaxTextUnits UTF-16 units per call. Keep a surrogate
// pair together and let the session pace each batch.
func sendText(ctx context.Context, text string, send func(context.Context, string) error) error {
	start, units := 0, 0
	for offset, char := range text {
		size := 1
		if char > 0xffff {
			size = 2
		}
		if units+size > protocol.MaxTextUnits {
			if err := send(ctx, text[start:offset]); err != nil {
				return err
			}
			start, units = offset, 0
		}
		units += size
	}
	if start < len(text) {
		return send(ctx, text[start:])
	}
	return nil
}
