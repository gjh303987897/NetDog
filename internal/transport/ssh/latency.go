package ssh

import (
	"context"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type LatencyState uint8

const (
	LatencyPending LatencyState = iota
	LatencyMeasured
	LatencyUnavailable
)

// LatencySample describes the round trip from the client to a hop in Route.
type LatencySample struct {
	Hop   int
	State LatencyState
	RTT   time.Duration
}

// MonitorLatency samples the authenticated route until the terminal is closed.
// The final hop also acts as the terminal keepalive. Reports can arrive
// concurrently and Hop is the zero-based index in Route.
func (c *Conn) MonitorLatency(interval, timeout time.Duration, report func(LatencySample)) {
	c.MonitorLatencyWithDisplay(interval, timeout, func() (time.Duration, <-chan struct{}) {
		return interval, nil
	}, report)
}

// MonitorLatencyWithDisplay shares the target RTT probe with keepalive. A zero
// display interval pauses jump probes and reports without pausing keepalive.
func (c *Conn) MonitorLatencyWithDisplay(keepalive, timeout time.Duration, display func() (time.Duration, <-chan struct{}), report func(LatencySample)) {
	var workers sync.WaitGroup
	for index, client := range c.hops {
		workers.Go(func() {
			c.monitorLatencyHop(client, index, index == len(c.hops)-1, keepalive, timeout, display, report)
		})
	}
	workers.Wait()
}

func (c *Conn) monitorLatencyHop(client *ssh.Client, index int, target bool, keepalive, timeout time.Duration, display func() (time.Duration, <-chan struct{}), report func(LatencySample)) {
	type result struct {
		rtt time.Duration
		err error
	}
	var lastProbe, lastReport time.Time
	for {
		interval, changed := display()
		if !target && interval == 0 {
			select {
			case <-c.done:
				return
			case <-changed:
				continue
			}
		}
		displayDue := lastReport.Add(interval)
		next := lastProbe.Add(keepalive)
		if !target || interval > 0 && displayDue.Before(next) {
			next = displayDue
		}
		now := time.Now()
		if delay := next.Sub(now); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-c.done:
				timer.Stop()
				return
			case <-changed:
				timer.Stop()
			case <-timer.C:
			}
			continue
		}
		select {
		case <-c.done:
			return
		default:
		}
		first := lastProbe.IsZero()
		lastProbe = now
		mustReport := interval > 0 && !now.Before(displayDue)
		if mustReport {
			lastReport = now
		}
		reply := make(chan result, 1)
		go func() {
			rtt, err := latencyProbe(client)
			reply <- result{rtt, err}
		}()
		wait := timeout
		if first && target {
			// Preserve the initial keepalive grace period while sampling
			// immediately on a newly opened terminal.
			wait += keepalive
		}
		timer := time.NewTimer(wait)
		sample := LatencySample{Hop: index, State: LatencyUnavailable}
		select {
		case <-c.done:
			timer.Stop()
			return
		case received := <-reply:
			timer.Stop()
			if received.err == nil {
				sample.State, sample.RTT = LatencyMeasured, received.rtt
			}
			if mustReport {
				report(sample)
			}
			if received.err != nil && target {
				_ = c.Close()
				return
			}
		case <-timer.C:
			if mustReport {
				report(sample)
			}
			if target {
				_ = c.Close()
				return
			}
			// A server can keep forwarding target traffic while ignoring a
			// global request. Never close the route or queue a second request
			// behind the unresolved one just to measure this jump.
			select {
			case <-c.done:
				return
			case <-reply:
			}
		}
	}
}

func latencyProbe(client *ssh.Client) (time.Duration, error) {
	started := time.Now()
	// Both a success and a failure reply prove a complete round trip.
	_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
	return time.Since(started), err
}

// MonitorClientLatency samples an existing SSH client until ctx is cancelled
// or the transport fails. A probe timeout only affects the reported latency.
func MonitorClientLatency(ctx context.Context, client *ssh.Client, interval, timeout time.Duration, report func(LatencySample)) {
	type result struct {
		rtt time.Duration
		err error
	}
	for ctx.Err() == nil {
		reply := make(chan result, 1)
		go func() {
			rtt, err := latencyProbe(client)
			reply <- result{rtt, err}
		}()
		timer := time.NewTimer(timeout)
		var received result
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case received = <-reply:
			timer.Stop()
			if received.err == nil {
				report(LatencySample{State: LatencyMeasured, RTT: received.rtt})
			} else {
				report(LatencySample{State: LatencyUnavailable})
			}
		case <-timer.C:
			report(LatencySample{State: LatencyUnavailable})
			// Keep at most one global request outstanding if the peer stalls.
			select {
			case <-ctx.Done():
				return
			case received = <-reply:
			}
		}
		if received.err != nil {
			return
		}
		timer.Reset(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
