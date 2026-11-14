package telnet

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestNegotiationAndData(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn := &Conn{raw: client, cols: 80, rows: 24}

	received := make(chan []byte, 1)
	go func() {
		_, _ = server.Write([]byte{iac, will, optEcho, 'h', 'i', iac, iac})
		buffer := make([]byte, 128)
		n, _ := server.Read(buffer)
		received <- append([]byte(nil), buffer[:n]...)
	}()
	buffer := make([]byte, 16)
	n, err := conn.Read(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if string(buffer[:n]) != "hi\xff" {
		t.Fatalf("data = %q", buffer[:n])
	}
	select {
	case reply := <-received:
		if !bytes.Equal(reply, []byte{iac, do, optEcho}) {
			t.Fatalf("reply = %v", reply)
		}
	case <-time.After(time.Second):
		t.Fatal("no negotiation reply")
	}
}

func TestWriteEscapesIAC(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn := &Conn{raw: client}
	go func() {
		_, _ = conn.Write([]byte{1, iac, 2})
	}()
	buffer := make([]byte, 8)
	n, err := server.Read(buffer)
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if !bytes.Equal(buffer[:n], []byte{1, iac, iac, 2}) {
		t.Fatalf("wire = %v", buffer[:n])
	}
}

func TestDial(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, _ := listener.Accept()
		if conn != nil {
			_, _ = conn.Write([]byte("hello"))
			defer conn.Close()
		}
	}()
	conn, err := Dial(context.Background(), listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	buffer := make([]byte, 8)
	n, err := conn.Read(buffer)
	if err != nil || string(buffer[:n]) != "hello" {
		t.Fatalf("read = %q, %v", buffer[:n], err)
	}
}

func TestPartialNegotiationIsBuffered(t *testing.T) {
	conn := &Conn{cols: 80, rows: 24}
	out, reply, consumed := conn.process([]byte{iac, will})
	if consumed != 0 || len(out) != 0 || len(reply) != 0 {
		t.Fatalf("out=%v reply=%v consumed=%d", out, reply, consumed)
	}
	out, reply, consumed = conn.process([]byte{iac, will, optEcho})
	if consumed != 3 || len(out) != 0 || !bytes.Equal(reply, []byte{iac, do, optEcho}) {
		t.Fatalf("out=%v reply=%v consumed=%d", out, reply, consumed)
	}
}
