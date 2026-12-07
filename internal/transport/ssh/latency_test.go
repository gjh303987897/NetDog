package ssh

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"netdog/internal/domain"
	"netdog/internal/testutil/sshtest"
)

func TestPausedLatencyDisplayStillKeepsSSHAlive(t *testing.T) {
	target := sshtest.Start(t, "target", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := DialRouteWithApproval(ctx, []domain.Host{target.Host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	changed := make(chan struct{})
	var enabled atomic.Bool
	samples := make(chan LatencySample, 1)
	go conn.MonitorLatencyWithDisplay(25*time.Millisecond, 500*time.Millisecond, func() (time.Duration, <-chan struct{}) {
		if enabled.Load() {
			return time.Second, nil
		}
		return 0, changed
	}, func(sample LatencySample) {
		select {
		case samples <- sample:
		default:
		}
	})
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for target.KeepAlives.Load() < 2 {
		select {
		case <-ctx.Done():
			t.Fatal("keepalive stopped with display disabled")
		case <-tick.C:
		}
	}
	select {
	case sample := <-samples:
		t.Fatalf("disabled display published %+v", sample)
	default:
	}
	enabled.Store(true)
	close(changed)
	select {
	case sample := <-samples:
		if sample.State != LatencyMeasured {
			t.Fatalf("unexpected latency reply: %+v", sample)
		}
	case <-ctx.Done():
		t.Fatal("latency did not resume")
	}
}

func TestClientLatencyTimeoutKeepsForwardingAndRecovers(t *testing.T) {
	service, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	go func() {
		conn, err := service.Accept()
		if err == nil {
			defer conn.Close()
			_, _ = io.WriteString(conn, "ready")
		}
	}()
	target := sshtest.Start(t, "target", map[string]string{"service.internal:80": service.Addr().String()})
	target.KeepAliveDelay.Store(int64(200 * time.Millisecond))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, err := DialClientRouteWithApproval(ctx, []domain.Host{target.Host}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	samples := make(chan LatencySample, 8)
	go MonitorClientLatency(ctx, client, 20*time.Millisecond, 80*time.Millisecond, func(sample LatencySample) {
		select {
		case samples <- sample:
		case <-ctx.Done():
		}
	})
	next := func() LatencySample {
		t.Helper()
		select {
		case sample := <-samples:
			return sample
		case <-ctx.Done():
			t.Fatal("missing latency measurement")
			return LatencySample{}
		}
	}
	if sample := next(); sample.State != LatencyUnavailable {
		t.Fatalf("latency should be unavailable after a stalled reply: %+v", sample)
	}
	target.KeepAliveDelay.Store(0)
	conn, err := client.DialContext(ctx, "tcp", "service.internal:80")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	data, err := io.ReadAll(conn)
	if err != nil || string(data) != "ready" {
		t.Fatalf("forwarding while the probe was stalled: %q, %v", data, err)
	}
	if sample := next(); sample.State != LatencyMeasured {
		t.Fatalf("probe did not recover after a late reply: %+v", sample)
	}
}

func TestTerminalLatencyMeasuresEachHopAndKeepsForwardingOnJumpTimeout(t *testing.T) {
	targetServer := sshtest.Start(t, "target", nil)
	target := targetServer.Host
	target.Hostname, target.Port, target.JumpHostID = "target.internal", 22, "inner"
	inner := sshtest.Start(t, "inner", map[string]string{
		"target.internal:22": net.JoinHostPort(targetServer.Host.Hostname, stringPort(targetServer.Host.Port)),
	})
	outer := sshtest.Start(t, "outer", map[string]string{
		"inner.internal:22": net.JoinHostPort(inner.Host.Hostname, stringPort(inner.Host.Port)),
	})
	next := inner.Host
	next.Hostname, next.Port, next.JumpHostID = "inner.internal", 22, "outer"
	outer.KeepAliveDelay.Store(int64(20 * time.Millisecond))
	inner.KeepAliveDelay.Store(int64(350 * time.Millisecond))
	targetServer.KeepAliveDelay.Store(int64(40 * time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := DialRouteWithApproval(ctx, []domain.Host{outer.Host, next, target}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	samples := make(chan LatencySample, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.MonitorLatency(150*time.Millisecond, 125*time.Millisecond, func(sample LatencySample) {
			select {
			case samples <- sample:
			case <-ctx.Done():
			}
		})
	}()
	received := make(map[int]LatencySample, 3)
	for len(received) < 3 {
		select {
		case sample := <-samples:
			if _, exists := received[sample.Hop]; !exists {
				received[sample.Hop] = sample
			}
		case <-ctx.Done():
			t.Fatalf("missing route latency samples: %+v", received)
		}
	}
	if sample := received[0]; sample.State != LatencyMeasured || sample.RTT < 20*time.Millisecond {
		t.Fatalf("outer jump did not report its own reply time: %+v", sample)
	}
	if sample := received[1]; sample.State != LatencyUnavailable || inner.KeepAlives.Load() != 1 {
		t.Fatalf("inner jump did not report a single pending probe timeout: %+v", sample)
	}
	if sample := received[2]; sample.State != LatencyMeasured || sample.RTT < 40*time.Millisecond {
		t.Fatalf("target did not report its own reply time: %+v", sample)
	}
	payload := []byte("SSH still accepts input")
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, payload); err != nil || string(payload) != "SSH still accepts input" {
		t.Fatalf("jump timeout interrupted the terminal: %q, %v", payload, err)
	}

	inner.KeepAliveDelay.Store(0)
	for recovered := false; !recovered; {
		select {
		case sample := <-samples:
			recovered = sample.Hop == 1 && sample.State == LatencyMeasured
		case <-ctx.Done():
			t.Fatal("jump samples did not resume after a late reply")
		}
	}
	_ = conn.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("latency monitor outlived the terminal")
	}
	waitRouteClosed(t, outer, inner, targetServer)
}
