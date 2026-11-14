package serial

import (
	"context"
	"testing"

	"go.bug.st/serial"

	"netcatty/internal/domain"
)

func TestParity(t *testing.T) {
	for value, want := range map[string]serial.Parity{
		"none": serial.NoParity, "odd": serial.OddParity, "even": serial.EvenParity,
		"mark": serial.MarkParity, "space": serial.SpaceParity,
	} {
		if got := parity(value); got != want {
			t.Fatalf("%s = %v, want %v", value, got, want)
		}
	}
}

func TestDialRequiresDevice(t *testing.T) {
	if _, err := Dial(context.Background(), domain.Host{}); err == nil {
		t.Fatal("empty device accepted")
	}
}

func TestDialMissingDevice(t *testing.T) {
	if _, err := Dial(context.Background(), domain.Host{Hostname: "/dev/does-not-exist", BaudRate: 9600}); err == nil {
		t.Fatal("missing device accepted")
	}
}
