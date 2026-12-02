package domain

import (
	"math"
	"time"
)

// SystemSnapshot describes the connected target, never an inferred jump host.
// Optional values stay nil until a counter is available and has a baseline.
type SystemSnapshot struct {
	Platform string
	Hostname string
	At       time.Time
	CPU      *float64
	Memory   SystemMemory
	Disks    []SystemDisk
	Network  []SystemNetwork
	DiskIO   []SystemDiskIO
	GPUs     []SystemGPU
}

type SystemMemory struct {
	Total, Available    uint64
	ReadRate, WriteRate *float64
}

type SystemDisk struct {
	Name, Mount string
	Total, Used uint64
}

type SystemNetwork struct {
	Name     string
	Received uint64
	Sent     uint64
	Download *float64
	Upload   *float64
}

type SystemDiskIO struct {
	Name       string
	ReadBytes  uint64
	WriteBytes uint64
	ReadRate   *float64
	WriteRate  *float64
}

type SystemGPU struct {
	Name        string
	Utilization *float64
	MemoryTotal uint64
	MemoryUsed  uint64
	Temperature *float64
}

func UsagePercent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return min(100, 100*float64(used)/float64(total))
}

// CounterRate rejects resets, interface replacement, invalid timing and
// overflow instead of showing a negative or enormous transfer speed.
func CounterRate(current, previous uint64, seconds float64) *float64 {
	if current < previous || seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil
	}
	value := float64(current-previous) / seconds
	if math.IsInf(value, 0) || math.IsNaN(value) {
		return nil
	}
	return &value
}

func (s *SystemSnapshot) ApplyRates(previous SystemSnapshot) {
	if s.Platform != previous.Platform || s.Hostname != previous.Hostname || previous.At.IsZero() {
		return
	}
	seconds := s.At.Sub(previous.At).Seconds()
	networks := make(map[string]SystemNetwork, len(previous.Network))
	for _, n := range previous.Network {
		networks[n.Name] = n
	}
	for i := range s.Network {
		n := &s.Network[i]
		if old, ok := networks[n.Name]; ok && n.Download == nil && n.Upload == nil {
			n.Download = CounterRate(n.Received, old.Received, seconds)
			n.Upload = CounterRate(n.Sent, old.Sent, seconds)
		}
	}
	disks := make(map[string]SystemDiskIO, len(previous.DiskIO))
	for _, d := range previous.DiskIO {
		disks[d.Name] = d
	}
	for i := range s.DiskIO {
		d := &s.DiskIO[i]
		if old, ok := disks[d.Name]; ok && d.ReadRate == nil && d.WriteRate == nil {
			d.ReadRate = CounterRate(d.ReadBytes, old.ReadBytes, seconds)
			d.WriteRate = CounterRate(d.WriteBytes, old.WriteBytes, seconds)
		}
	}
}
