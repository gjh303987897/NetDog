package sftp

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
)

func TestReadWriteList(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	server, err := sftp.NewServer(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	raw, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{sftp: raw}
	defer client.Close()

	dir := t.TempDir()
	file := filepath.Join(dir, "hello.txt")
	if err := client.Write(file, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	data, err := client.Read(file, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("data = %q", data)
	}
	entries, err := client.List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("entries = %+v", entries)
	}
	if info, err := os.Stat(file); err != nil || info.Size() != 5 {
		t.Fatalf("file stat = %v, %v", info, err)
	}
	unused, err := client.OpenUpload(file, 2)
	if err != nil {
		t.Fatal(err)
	}
	_ = unused.Close()
	file2 := filepath.Join(dir, "resume.txt")
	if err := client.Write(file2, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	writer, err := client.OpenUpload(file2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("LLO")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, err := client.Read(file2, 1024)
	if err != nil || string(resumed) != "heLLO" {
		t.Fatalf("resumed = %q, %v", resumed, err)
	}
	var walked []string
	if err := client.Walk(dir, func(entry Entry) error {
		walked = append(walked, entry.Name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(walked) != 2 {
		t.Fatalf("walked = %v", walked)
	}
}
