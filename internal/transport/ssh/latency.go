package ssh

import (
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
	var workers sync.WaitGroup
	for index, client := range c.hops {
		workers.Go(func() {
			c.monitorLatencyHop(client, index, index == len(c.hops)-1, interval, timeout, report)
		})
	}
	workers.Wait()
}

func (c *Conn) monitorLatencyHop(client *ssh.Client, index int, target bool, interval, timeout time.Duration, report func(LatencySample)) {
	type result struct {
		rtt time.Duration
		err error
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for first := true; ; first = false {
		if first {
			select {
			case <-c.done:
				return
			default:
			}
		} else {
			select {
			case <-c.done:
				return
			case <-ticker.C:
			}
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
			wait += interval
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
			report(sample)
			if received.err != nil && target {
				_ = c.Close()
				return
			}
		case <-timer.C:
			report(sample)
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
