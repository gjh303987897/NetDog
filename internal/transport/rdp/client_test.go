package rdp

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"
	"time"

	protocol "github.com/hq0101/rdp-go"
	"github.com/hq0101/rdp-go/pdu"

	"netdog/internal/transport/remotedesktop"
)

func TestRDPTextKeepsSurrogatePairsTogether(t *testing.T) {
	text := strings.Repeat("a", protocol.MaxTextUnits-1) + "🐕中文"
	var received strings.Builder
	err := sendText(t.Context(), text, func(_ context.Context, batch string) error {
		if err := protocol.ValidateTextInput(batch); err != nil {
			return err
		}
		received.WriteString(batch)
		return nil
	})
	if err != nil || received.String() != text {
		t.Fatalf("long text did not survive RDP batching: %v", err)
	}
}

func TestRDPViewerPaintsBitmapAndHandlesNewResolution(t *testing.T) {
	display, err := newDisplay(protocol.SessionInfo{Width: 2, Height: 2, BitsPerPixel: 32})
	if err != nil {
		t.Fatal(err)
	}
	// A slow-path Bitmap Update of one blue pixel in the lower right corner.
	payload := []byte{1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 32, 0, 0, 0, 4, 0, 200, 40, 30, 0}
	if err := display.apply(protocol.Event{Kind: protocol.EventData, DataType: pdu.Update, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if frame := display.snapshot(); frame == nil || frame.RGBAAt(1, 1) != (color.RGBA{30, 40, 200, 255}) {
		t.Fatalf("wrong RDP bitmap: %v", frame)
	}
	if err := display.apply(protocol.Event{Kind: protocol.EventActivated, Info: protocol.SessionInfo{Width: 3, Height: 2}}); err != nil {
		t.Fatal(err)
	}
	if frame := display.snapshot(); frame == nil || frame.Bounds() != image.Rect(0, 0, 3, 2) {
		t.Fatalf("display did not resize: %v", frame)
	}
	if err := display.apply(protocol.Event{Kind: protocol.EventActivated, Info: protocol.SessionInfo{Width: 65535, Height: 65535}}); !errors.Is(err, remotedesktop.ErrSize) {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestRDPLive(t *testing.T) {
	address := os.Getenv("NETDOG_TEST_RDP_ADDRESS")
	if address == "" {
		t.Skip("set NETDOG_TEST_RDP_ADDRESS to exercise a dedicated RDP test server")
	}
	user, password := os.Getenv("NETDOG_TEST_RDP_USER"), os.Getenv("NETDOG_TEST_RDP_PASSWORD")
	pin := os.Getenv("NETDOG_TEST_RDP_PIN")
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if err := Test(ctx, address, user, "", password, pin); err != nil {
		t.Fatalf("authenticate test server: %v", err)
	}
	client, err := Open(ctx, address, user, "", password, pin)
	if err != nil {
		t.Fatalf("open test server desktop: %v", err)
	}
	defer client.Close()
	frames, done := make(chan *image.RGBA, 1), make(chan error, 1)
	go func() {
		done <- client.Run(ctx, func(frame *image.RGBA) {
			select {
			case frames <- frame:
			default:
			}
		})
	}()
	select {
	case frame := <-frames:
		if frame.Bounds().Empty() {
			t.Fatal("empty desktop frame")
		}
		if err := client.Send(ctx, remotedesktop.Input{Kind: remotedesktop.Move, X: 10, Y: 10}); err != nil {
			t.Fatal(err)
		}
	case err := <-done:
		t.Fatalf("test server closed before rendering: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RDP read did not cancel")
	}
}
