package domain

import (
	"math"
	"testing"
	"time"
)

func TestMonitorRatesBaselinesResetsAndTargets(t *testing.T) {
	start := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	old := SystemSnapshot{Platform: "linux", Hostname: "target", At: start,
		Network: []SystemNetwork{{Name: "eth0", Received: 100, Sent: 200}},
		DiskIO:  []SystemDiskIO{{Name: "sda", ReadBytes: 1000, WriteBytes: 2000}},
	}
	fresh := SystemSnapshot{Platform: "linux", Hostname: "target", At: start.Add(2 * time.Second),
		Network: []SystemNetwork{{Name: "eth0", Received: 300, Sent: 240}, {Name: "eth1", Received: 999}},
		DiskIO:  []SystemDiskIO{{Name: "sda", ReadBytes: 1800, WriteBytes: 2200}},
	}
	fresh.ApplyRates(old)
	if n := fresh.Network[0]; n.Download == nil || *n.Download != 100 || n.Upload == nil || *n.Upload != 20 {
		t.Fatalf("network rates: %+v", n)
	}
	if d := fresh.DiskIO[0]; d.ReadRate == nil || *d.ReadRate != 400 || *d.WriteRate != 100 {
		t.Fatalf("disk rates: %+v", d)
	}
	if fresh.Network[1].Download != nil {
		t.Fatal("new interface has no baseline")
	}
	for _, tc := range []struct {
		now, old uint64
		seconds  float64
	}{
		{10, 20, 1}, {20, 10, 0}, {20, 10, -1}, {20, 10, math.NaN()}, {20, 10, math.Inf(1)},
	} {
		if CounterRate(tc.now, tc.old, tc.seconds) != nil {
			t.Fatalf("invalid delta accepted: %+v", tc)
		}
	}
	other := SystemSnapshot{Platform: "linux", Hostname: "another-target", At: start.Add(time.Second), Network: []SystemNetwork{{Name: "eth0", Received: 300}}}
	other.ApplyRates(old)
	if other.Network[0].Download != nil {
		t.Fatal("counters crossed target identities")
	}
	if UsagePercent(20, 10) != 100 || UsagePercent(100, 0) != 0 {
		t.Fatal("unbounded usage")
	}
}
