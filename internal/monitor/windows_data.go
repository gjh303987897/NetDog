package monitor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"netcatty/internal/domain"
)

var gpuEngine = regexp.MustCompile(`(?i)luid_([0-9a-fx]+_[0-9a-fx]+)_phys_([0-9]+)_eng_([0-9]+)_`)

func (c *Collector) parseWindows(data []byte) (domain.SystemSnapshot, error) {
	var raw struct {
		Hostname  string  `json:"hostname"`
		Total     uint64  `json:"total"`
		Available uint64  `json:"available"`
		CPUIdle   *uint64 `json:"cpuIdle"`
		CPUTotal  *uint64 `json:"cpuTotal"`
		Network   []struct {
			Name     string `json:"name"`
			Received uint64 `json:"received"`
			Sent     uint64 `json:"sent"`
		} `json:"network"`
		Disks []struct {
			Name  string `json:"name"`
			Total uint64 `json:"total"`
			Used  uint64 `json:"used"`
		} `json:"disks"`
		IO []struct {
			Name  string   `json:"name"`
			Read  *float64 `json:"read"`
			Write *float64 `json:"write"`
		} `json:"io"`
		Nvidia  []string `json:"nvidia"`
		Video   []string `json:"video"`
		Engines []struct {
			Name  string  `json:"name"`
			Usage float64 `json:"usage"`
		} `json:"engines"`
	}
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte{0xef, 0xbb, 0xbf})
	if err := json.Unmarshal(data, &raw); err != nil || raw.Hostname == "" {
		return domain.SystemSnapshot{}, fmt.Errorf("unrecognized Windows metrics response")
	}
	s := domain.SystemSnapshot{Hostname: raw.Hostname, Memory: domain.SystemMemory{
		Total: raw.Total, Available: min(raw.Available, raw.Total),
	}}
	if raw.CPUTotal != nil && raw.CPUIdle != nil {
		s.CPU = c.cpuUsage(*raw.CPUTotal, *raw.CPUIdle)
	}
	for _, n := range raw.Network {
		s.Network = append(s.Network, domain.SystemNetwork{Name: n.Name, Received: n.Received, Sent: n.Sent})
	}
	for _, d := range raw.Disks {
		if d.Total > 0 {
			s.Disks = append(s.Disks, domain.SystemDisk{Name: d.Name, Mount: d.Name, Total: d.Total, Used: min(d.Used, d.Total)})
		}
	}
	for _, d := range raw.IO {
		s.DiskIO = append(s.DiskIO, domain.SystemDiskIO{Name: d.Name, ReadRate: d.Read, WriteRate: d.Write})
	}
	s.GPUs = nvidiaGPUs(strings.Join(raw.Nvidia, "\n"))
	if len(s.GPUs) == 0 {
		// Sum process utilization per physical GPU engine, then take the
		// busiest engine, rather than adding concurrent engines above 100%.
		engines := map[string]map[string]float64{}
		for _, e := range raw.Engines {
			m := gpuEngine.FindStringSubmatch(e.Name)
			if len(m) != 4 || e.Usage < 0 {
				continue
			}
			id := m[1] + "/phys_" + m[2]
			if engines[id] == nil {
				engines[id] = map[string]float64{}
			}
			engines[id][m[3]] += e.Usage
		}
		ids := make([]string, 0, len(engines))
		for id := range engines {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for index, id := range ids {
			var busy float64
			for _, n := range engines[id] {
				busy = max(busy, n)
			}
			busy = min(100, busy)
			s.GPUs = append(s.GPUs, domain.SystemGPU{Name: fmt.Sprintf("GPU %d", index), Utilization: &busy})
		}
		// Inventory is separate: WMI video enumeration does not reliably map
		// to phys_N, and AdapterRAM is a 32-bit value on many drivers.
		for _, name := range raw.Video {
			s.GPUs = append(s.GPUs, domain.SystemGPU{Name: name})
		}
	}
	return s, nil
}
