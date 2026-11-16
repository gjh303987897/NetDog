package monitor

import (
	"encoding/csv"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"netcatty/internal/domain"
)

func uintValue(text string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(text), 10, 64)
	return n
}

func number(text string) *float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return nil
	}
	return &n
}

func percent(text string) *float64 {
	n := number(text)
	if n != nil && *n > 100 {
		*n = 100
	}
	return n
}

func sections(text string) (map[string]string, error) {
	data := make(map[string]string)
	builders := make(map[string]*strings.Builder)
	key := ""
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "__NETCATTY_") && strings.HasSuffix(line, "__") {
			key = strings.TrimSuffix(strings.TrimPrefix(line, "__NETCATTY_"), "__")
			data[key] = ""
			builders[key] = &strings.Builder{}
			continue
		}
		if key != "" {
			builders[key].WriteString(line)
			builders[key].WriteByte('\n')
		}
	}
	for key, builder := range builders {
		data[key] = builder.String()
	}
	if _, ok := data["END"]; !ok || strings.TrimSpace(data["HOST"]) == "" {
		return nil, fmt.Errorf("incomplete or unrecognized system metrics response")
	}
	return data, nil
}

func (c *Collector) cpuUsage(total, idle uint64) *float64 {
	var result *float64
	if c.cpuTotal != 0 && total > c.cpuTotal && idle >= c.cpuIdle {
		all, rest := total-c.cpuTotal, idle-c.cpuIdle
		if rest <= all {
			value := 100 * (1 - float64(rest)/float64(all))
			result = &value
		}
	}
	c.cpuTotal, c.cpuIdle = total, idle
	return result
}

func (c *Collector) parseLinux(text string) (domain.SystemSnapshot, error) {
	data, err := sections(text)
	if err != nil {
		return domain.SystemSnapshot{}, err
	}
	s := domain.SystemSnapshot{Hostname: strings.TrimSpace(data["HOST"])}
	cpu := strings.Fields(data["CPU"])
	if len(cpu) >= 5 && cpu[0] == "cpu" {
		var total uint64
		// guest and guest_nice are included in user/nice already.
		for _, n := range cpu[1:min(9, len(cpu))] {
			total += uintValue(n)
		}
		idle := uintValue(cpu[4])
		if len(cpu) > 5 {
			idle += uintValue(cpu[5])
		}
		s.CPU = c.cpuUsage(total, idle)
	}
	memory := map[string]uint64{}
	for _, line := range strings.Split(data["MEM"], "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			memory[strings.TrimSuffix(f[0], ":")] = uintValue(f[1]) * 1024
		}
	}
	s.Memory.Total = memory["MemTotal"]
	available, ok := memory["MemAvailable"]
	if !ok {
		available = memory["MemFree"] + memory["Buffers"] + memory["Cached"] + memory["SReclaimable"]
		if shmem := memory["Shmem"]; available >= shmem {
			available -= shmem
		}
	}
	s.Memory.Available = min(available, s.Memory.Total)
	s.Disks = parseDisks(data["DISK"])
	for _, line := range strings.Split(data["NET"], "\n") {
		name, values, ok := strings.Cut(line, ":")
		f := strings.Fields(values)
		name = strings.TrimSpace(name)
		if ok && name != "lo" && len(f) >= 9 {
			s.Network = append(s.Network, domain.SystemNetwork{Name: name, Received: uintValue(f[0]), Sent: uintValue(f[8])})
		}
	}
	for _, line := range strings.Split(data["IO"], "\n") {
		f := strings.Fields(line)
		if len(f) >= 8 {
			s.DiskIO = append(s.DiskIO, domain.SystemDiskIO{
				Name: f[0], ReadBytes: uintValue(f[3]) * 512, WriteBytes: uintValue(f[7]) * 512,
			})
		}
	}
	s.GPUs = nvidiaGPUs(data["GPU"])
	for _, line := range strings.Split(data["DRM"], "\n") {
		f := strings.Split(line, "|")
		if len(f) == 4 {
			s.GPUs = append(s.GPUs, domain.SystemGPU{Name: f[0], Utilization: percent(f[1]),
				MemoryUsed: uintValue(f[2]), MemoryTotal: uintValue(f[3])})
		}
	}
	return s, nil
}

func parseDisks(text string) []domain.SystemDisk {
	var disks []domain.SystemDisk
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || !strings.HasSuffix(f[4], "%") {
			continue
		}
		total := uintValue(f[1]) * 1024
		if total == 0 {
			continue
		}
		disks = append(disks, domain.SystemDisk{
			Name: f[0], Mount: strings.Join(f[5:], " "), Total: total, Used: min(uintValue(f[2])*1024, total),
		})
	}
	return disks
}

func nvidiaGPUs(text string) []domain.SystemGPU {
	var result []domain.SystemGPU
	reader := csv.NewReader(strings.NewReader(text))
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1
	for {
		f, err := reader.Read()
		if err != nil {
			break
		}
		if len(f) != 5 {
			continue
		}
		gpu := domain.SystemGPU{Name: strings.TrimSpace(f[0]), Utilization: percent(f[1]), Temperature: number(f[4])}
		if n := number(f[2]); n != nil {
			gpu.MemoryUsed = uint64(*n * (1 << 20))
		}
		if n := number(f[3]); n != nil {
			gpu.MemoryTotal = uint64(*n * (1 << 20))
		}
		result = append(result, gpu)
	}
	return result
}

var (
	macIdle       = regexp.MustCompile(`([0-9.]+)% idle`)
	pageSize      = regexp.MustCompile(`page size of ([0-9]+) bytes`)
	macGPUUsage   = regexp.MustCompile(`"(?:Device|GPU Core) Utilization %"=([0-9]+)`)
	macGPUName    = regexp.MustCompile(`"(?:model|IOClass)" = "?([^"\n]+)"?`)
	macDiskRead   = regexp.MustCompile(`"Bytes \(Read\)"\s*=\s*(0x[0-9a-fA-F]+|[0-9]+)`)
	macDiskWrite  = regexp.MustCompile(`"Bytes \(Write\)"\s*=\s*(0x[0-9a-fA-F]+|[0-9]+)`)
	macRegistryID = regexp.MustCompile(`\bid (0x[0-9a-fA-F]+)`)
)

func parseDarwin(text string) (domain.SystemSnapshot, error) {
	data, err := sections(text)
	if err != nil {
		return domain.SystemSnapshot{}, err
	}
	s := domain.SystemSnapshot{Hostname: strings.TrimSpace(data["HOST"])}
	for _, line := range strings.Split(data["CPU"], "\n") {
		if !strings.Contains(line, "CPU usage:") {
			continue
		}
		if match := macIdle.FindStringSubmatch(line); len(match) == 2 {
			if idle := percent(match[1]); idle != nil {
				busy := 100 - *idle
				s.CPU = &busy // top's second sample supersedes its initial one.
			}
		}
	}
	s.Memory.Total = uintValue(strings.TrimSpace(data["TOTAL"]))
	var pages uint64
	for _, line := range strings.Split(data["MEM"], "\n") {
		key, value, _ := strings.Cut(line, ":")
		switch key {
		case "Pages free", "Pages inactive", "Pages speculative":
			pages += uintValue(strings.TrimSuffix(strings.TrimSpace(value), "."))
		}
	}
	if match := pageSize.FindStringSubmatch(data["MEM"]); len(match) == 2 {
		s.Memory.Available = min(pages*uintValue(match[1]), s.Memory.Total)
	} else {
		s.Memory.Total = 0 // Never assume a 4 KiB page on Apple Silicon.
	}
	s.Disks = parseDisks(data["DISK"])
	var rx, tx int = -1, -1
	columns := 0
	seen := map[string]bool{}
	for _, line := range strings.Split(data["NET"], "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "Name" {
			columns = len(f)
			for i, field := range f {
				if field == "Ibytes" {
					rx = i
				}
				if field == "Obytes" {
					tx = i
				}
			}
			continue
		}
		if rx < 0 || tx < 0 || len(f) < 3 || !strings.HasPrefix(f[2], "<Link#") {
			continue
		}
		// Point-to-point links can have a blank Address column. Numeric
		// columns align from the right even when Fields drops that blank.
		received, sent := len(f)-(columns-rx), len(f)-(columns-tx)
		if received < 3 || sent < 3 || len(f) <= max(received, sent) {
			continue
		}
		name := strings.TrimSuffix(f[0], "*")
		if seen[name] || name == "lo0" {
			continue
		}
		seen[name] = true
		s.Network = append(s.Network, domain.SystemNetwork{Name: name, Received: uintValue(f[received]), Sent: uintValue(f[sent])})
	}
	// IOAccelerator exposes utilization on some driver/OS combinations. No
	// sudo/powermetrics prompt or assumed zero when a driver omits this data.
	for _, block := range strings.Split(data["GPU"], "+-o ")[1:] {
		name := strings.TrimSpace(strings.SplitN(block, "\n", 2)[0])
		if i := strings.Index(name, " <class "); i >= 0 {
			name = name[:i]
		}
		if match := macGPUName.FindStringSubmatch(block); len(match) == 2 {
			name = match[1]
		}
		gpu := domain.SystemGPU{Name: name}
		if match := macGPUUsage.FindStringSubmatch(block); len(match) == 2 {
			gpu.Utilization = percent(match[1])
		}
		s.GPUs = append(s.GPUs, gpu)
	}
	for _, block := range strings.Split(data["IO"], "+-o ")[1:] {
		read, write := macDiskRead.FindStringSubmatch(block), macDiskWrite.FindStringSubmatch(block)
		if len(read) != 2 || len(write) != 2 {
			continue
		}
		name := strings.TrimSpace(strings.SplitN(block, "\n", 2)[0])
		if id := macRegistryID.FindStringSubmatch(name); len(id) == 2 {
			name = "Disk " + id[1] // Stable driver identity, not enumeration order.
		}
		readBytes, _ := strconv.ParseUint(read[1], 0, 64)
		writeBytes, _ := strconv.ParseUint(write[1], 0, 64)
		s.DiskIO = append(s.DiskIO, domain.SystemDiskIO{Name: name, ReadBytes: readBytes, WriteBytes: writeBytes})
	}
	return s, nil
}
