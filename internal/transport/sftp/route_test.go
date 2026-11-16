package sftp

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/testutil/sshtest"
)

func TestSFTPThroughJumpHost(t *testing.T) {
	target := sshtest.Start(t, "device", nil)
	address := net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port))
	jump := sshtest.Start(t, "jump", map[string]string{"device.internal:22": address})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "device.internal", 22, jump.Host.ID
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := DialRouteWithApproval(ctx, []domain.Host{jump.Host, host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Write("/hello.txt", []byte("SFTP through a jump")); err != nil {
		t.Fatal(err)
	}
	data, err := client.Read("/hello.txt", 1024)
	if err != nil || string(data) != "SFTP through a jump" {
		t.Fatalf("data=%q err=%v", data, err)
	}
	entries, err := client.List("/")
	if err != nil || len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("entries=%v err=%v", entries, err)
	}
}
