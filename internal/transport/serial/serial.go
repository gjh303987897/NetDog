package serial

import (
	"context"
	"fmt"
	"sync"

	"go.bug.st/serial"

	"netcatty/internal/domain"
)

// Conn adapts a serial port to the terminal connection contract.
type Conn struct {
	port serial.Port
	once sync.Once
}

// Dial opens the host device.
func Dial(ctx context.Context, host domain.Host) (*Conn, error) {
	if host.Hostname == "" {
		return nil, fmt.Errorf("serial device is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mode := &serial.Mode{
		BaudRate: host.BaudRate,
		DataBits: host.DataBits,
		StopBits: serial.StopBits(host.StopBits),
		Parity:   parity(host.Parity),
	}
	if mode.BaudRate <= 0 {
		mode.BaudRate = 115200
	}
	if mode.DataBits == 0 {
		mode.DataBits = 8
	}
	if mode.StopBits == 0 {
		mode.StopBits = serial.OneStopBit
	}
	port, err := serial.Open(host.Hostname, mode)
	if err != nil {
		return nil, err
	}
	return &Conn{port: port}, nil
}

func (c *Conn) Read(p []byte) (int, error)  { return c.port.Read(p) }
func (c *Conn) Write(p []byte) (int, error) { return c.port.Write(p) }
func (c *Conn) Resize(int, int) error       { return nil }

// Close closes the device once.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() { err = c.port.Close() })
	return err
}

func parity(value string) serial.Parity {
	switch value {
	case "odd":
		return serial.OddParity
	case "even":
		return serial.EvenParity
	case "mark":
		return serial.MarkParity
	case "space":
		return serial.SpaceParity
	default:
		return serial.NoParity
	}
}
