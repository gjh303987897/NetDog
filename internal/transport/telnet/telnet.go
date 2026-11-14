package telnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	se   = 240

	optBinary = 0
	optEcho   = 1
	optSGA    = 3
	optTTYPE  = 24
	optNAWS   = 31
)

// Conn is a Telnet connection with negotiation and IAC filtering.
type Conn struct {
	raw     net.Conn
	mu      sync.Mutex
	writeMu sync.Mutex
	input   []byte
	pending []byte
	cols    int
	rows    int
}

// Dial opens a Telnet connection.
func Dial(ctx context.Context, address string) (*Conn, error) {
	dialer := net.Dialer{Timeout: 15 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return &Conn{raw: raw, cols: 80, rows: 24}, nil
}

// Read returns application bytes, handling and replying to negotiation.
func (c *Conn) Read(p []byte) (int, error) {
	for {
		c.mu.Lock()
		if len(c.input) > 0 {
			n := copy(p, c.input)
			c.input = c.input[n:]
			c.mu.Unlock()
			return n, nil
		}
		c.mu.Unlock()

		buffer := make([]byte, 4096)
		n, err := c.raw.Read(buffer)
		if n > 0 {
			data := append(append([]byte(nil), c.pending...), buffer[:n]...)
			output, reply, consumed := c.process(data)
			c.pending = append(c.pending[:0], data[consumed:]...)
			if len(reply) > 0 {
				_, _ = c.raw.Write(reply)
			}
			if len(output) > 0 {
				c.mu.Lock()
				c.input = append(c.input, output...)
				c.mu.Unlock()
				continue
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(c.input) > 0 {
				continue
			}
			return 0, err
		}
	}
}

// Write sends bytes, escaping IAC.
func (c *Conn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	escaped := bytes.ReplaceAll(p, []byte{iac}, []byte{iac, iac})
	_, err := c.raw.Write(escaped)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Resize tells the server the terminal size through NAWS.
func (c *Conn) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	c.mu.Lock()
	c.cols, c.rows = cols, rows
	c.mu.Unlock()
	payload := []byte{
		iac, sb, optNAWS,
		byte(cols >> 8), byte(cols),
		byte(rows >> 8), byte(rows),
		iac, se,
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.raw.Write(payload)
	return err
}

// Close closes the connection.
func (c *Conn) Close() error { return c.raw.Close() }

func (c *Conn) process(data []byte) (output, reply []byte, consumed int) {
	for i := 0; i < len(data); {
		if data[i] != iac {
			output = append(output, data[i])
			i++
			continue
		}
		if i+1 >= len(data) {
			return output, reply, i
		}
		command := data[i+1]
		switch command {
		case iac:
			output = append(output, iac)
			i += 2
		case will, wont, do, dont:
			if i+2 >= len(data) {
				return output, reply, i
			}
			option := data[i+2]
			reply = append(reply, negotiate(command, option)...)
			if command == do && option == optNAWS {
				reply = append(reply, naws(c.cols, c.rows)...)
			}
			i += 3
		case sb:
			end := bytes.Index(data[i+2:], []byte{iac, se})
			if end < 0 {
				return output, reply, i
			}
			sub := data[i+2 : i+2+end]
			if len(sub) > 0 && sub[0] == optTTYPE && len(sub) > 1 && sub[1] == 1 {
				reply = append(reply, iac, sb, optTTYPE, 0, 'x', 't', 'e', 'r', 'm', '-', '2', '5', '6', 'c', 'o', 'l', 'o', 'r', iac, se)
			}
			i += 2 + end + 2
		default:
			i += 2
		}
	}
	return output, reply, len(data)
}

func negotiate(command, option byte) []byte {
	supported := option == optBinary || option == optSGA || option == optNAWS || option == optTTYPE || option == optEcho
	switch command {
	case will:
		if supported {
			return []byte{iac, do, option}
		}
		return []byte{iac, dont, option}
	case do:
		if supported {
			return []byte{iac, will, option}
		}
		return []byte{iac, wont, option}
	}
	return nil
}

func naws(cols, rows int) []byte {
	return []byte{
		iac, sb, optNAWS,
		byte(cols >> 8), byte(cols),
		byte(rows >> 8), byte(rows),
		iac, se,
	}
}

// Address formats a Telnet address.
func Address(host string, port int) (string, error) {
	if host == "" {
		return "", fmt.Errorf("hostname is required")
	}
	if port == 0 {
		port = 23
	}
	return net.JoinHostPort(host, fmt.Sprint(port)), nil
}
