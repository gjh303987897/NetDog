package monitor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

const linuxFixture = `__NETCATTY_HOST__
linux-target
__NETCATTY_CPU__
cpu 100 20 30 800 20 10 10 10 50 0
__NETCATTY_MEM__
MemTotal: 1000000 kB
MemAvailable: 600000 kB
__NETCATTY_DISK__
Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/sda1 100000 30000 70000 30% /
/dev/sdb1 200000 40000 160000 20% /data with spaces
__NETCATTY_NET__
Inter-| Receive | Transmit
 eth0: 1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0
 lo: 100 1 0 0 0 0 0 0 100 1 0 0 0 0 0 0
__NETCATTY_IO__
sda 1 0 100 0 2 0 200 0 0 0 0
__NETCATTY_GPU__
"NVIDIA, example", 30, 512, 4096, 55
GPU without counters, [N/A], [N/A], [N/A], [N/A]
__NETCATTY_DRM__
card1|45|1073741824|4294967296
__NETCATTY_END__
`

func TestLinuxMetricsAndIntervalCPU(t *testing.T) {
	c := New(nil, "linux")
	a, err := c.parseLinux(linuxFixture)
	if err != nil || a.CPU != nil || a.Memory.Total != 1024000000 || a.Memory.Available != 614400000 {
		t.Fatalf("Linux first sample: %+v %v", a, err)
	}
	// 100 additional ticks, 60 idle => 40% busy; guest ticks excluded.
	b, err := c.parseLinux(strings.Replace(linuxFixture, "cpu 100 20 30 800 20 10 10 10 50 0", "cpu 140 20 30 860 20 10 10 10 90 0", 1))
	if err != nil || b.CPU == nil || *b.CPU < 39.99 || *b.CPU > 40.01 {
		t.Fatalf("Linux CPU: %v %v", b.CPU, err)
	}
	if len(a.Disks) != 2 || a.Disks[1].Mount != "/data with spaces" || len(a.Network) != 1 || a.Network[0].Sent != 2000 {
		t.Fatalf("disk/network parse: %+v", a)
	}
	if len(a.DiskIO) != 1 || a.DiskIO[0].ReadBytes != 51200 || a.DiskIO[0].WriteBytes != 102400 {
		t.Fatalf("disk counters: %+v", a.DiskIO)
	}
	if len(a.GPUs) != 3 || a.GPUs[0].Name != "NVIDIA, example" || *a.GPUs[0].Utilization != 30 || a.GPUs[1].Utilization != nil || *a.GPUs[2].Utilization != 45 {
		t.Fatalf("GPU counters: %+v", a.GPUs)
	}
	reset, err := c.parseLinux(linuxFixture)
	if err != nil || reset.CPU != nil {
		t.Fatal("CPU reset produced a bogus percentage")
	}
}

func TestMacOSMetricsUseActualPageSizeAndDeduplicateNetwork(t *testing.T) {
	text := `__NETCATTY_HOST__
mac-target
__NETCATTY_CPU__
CPU usage: 5.0% user, 5.0% sys, 90.0% idle
CPU usage: 20.0% user, 10.0% sys, 70.0% idle
__NETCATTY_TOTAL__
17179869184
__NETCATTY_MEM__
Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free: 100000.
Pages inactive: 200000.
Pages speculative: 1000.
__NETCATTY_DISK__
/dev/disk3s1 100000 25000 75000 25% /
__NETCATTY_NET__
Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll
en0 1500 <Link#4> 00:00:00:00:00:01 10 0 1000 20 0 2000 0
en0 1500 192.168.1 192.168.1.2 10 0 1000 20 0 2000 0
utun0 1380 <Link#5> 5 0 333 6 0 444 0
lo0 16384 <Link#1> 00:00:00:00:00:00 1 0 100 1 0 100 0
__NETCATTY_GPU__
+-o AGXAccelerator <class AGXAccelerator>
  "IOClass" = "AGXAccelerator"
  "PerformanceStatistics" = {"Device Utilization %"=35}
__NETCATTY_IO__
+-o IOBlockStorageDriver <class IOBlockStorageDriver, id 0x10000a, registered>
  "Statistics" = {"Bytes (Read)"=123456,"Bytes (Write)"=0x800}
__NETCATTY_END__
`
	s, err := parseDarwin(text)
	if err != nil || s.CPU == nil || *s.CPU != 30 || s.Memory.Available != 301000*16384 {
		t.Fatalf("macOS CPU/memory: %+v %v", s, err)
	}
	if len(s.Network) != 2 || s.Network[0].Received != 1000 || s.Network[0].Sent != 2000 ||
		s.Network[1].Received != 333 || s.Network[1].Sent != 444 {
		t.Fatalf("macOS network duplicated: %+v", s.Network)
	}
	if len(s.GPUs) != 1 || s.GPUs[0].Utilization == nil || *s.GPUs[0].Utilization != 35 {
		t.Fatalf("macOS GPU: %+v", s.GPUs)
	}
	if len(s.DiskIO) != 1 || s.DiskIO[0].Name != "Disk 0x10000a" || s.DiskIO[0].ReadBytes != 123456 || s.DiskIO[0].WriteBytes != 2048 {
		t.Fatalf("macOS disk I/O: %+v", s.DiskIO)
	}
}

func TestWindowsCountersAndMissingProviders(t *testing.T) {
	c := New(nil, "windows")
	text := `{"hostname":"win-target","total":17179869184,"available":8589934592,"cpuIdle":800,"cpuTotal":1000,
 "network":[{"name":"Ethernet","received":123,"sent":456}],"disks":[{"name":"C:","total":10000,"used":3000}],
 "io":[{"name":"0 C:","read":1000,"write":2000}],"nvidia":[],"video":["AMD Radeon"],
 "engines":[{"name":"pid_1_luid_0x0_0x1_phys_0_eng_0_engtype_3D","usage":20},{"name":"pid_2_luid_0x0_0x1_phys_0_eng_0_engtype_3D","usage":30},
 {"name":"pid_1_luid_0x0_0x1_phys_0_eng_1_engtype_Copy","usage":40}]}`
	s, err := c.parseWindows([]byte(text))
	if err != nil || s.CPU != nil || len(s.Disks) != 1 || len(s.GPUs) != 2 || *s.GPUs[0].Utilization != 50 || s.GPUs[1].Utilization != nil {
		t.Fatalf("Windows first sample: %+v %v", s, err)
	}
	next := strings.NewReplacer(`"cpuIdle":800`, `"cpuIdle":850`, `"cpuTotal":1000`, `"cpuTotal":1100`).Replace(text)
	s, err = c.parseWindows([]byte(next))
	if err != nil || s.CPU == nil || *s.CPU != 50 {
		t.Fatalf("Windows interval CPU: %+v %v", s, err)
	}
	missing, err := c.parseWindows([]byte(`{"hostname":"restricted"}`))
	if err != nil || missing.CPU != nil || missing.Memory.Total != 0 || len(missing.GPUs) != 0 {
		t.Fatal("missing provider fabricated metrics")
	}
	twoAdapters := `{"hostname":"dual-gpu","engines":[
		{"name":"pid_1_luid_0x0_0x1_phys_0_eng_0_engtype_3D","usage":20},
		{"name":"pid_2_luid_0x0_0x2_phys_0_eng_0_engtype_3D","usage":30}]}`
	multiple, err := c.parseWindows([]byte(twoAdapters))
	if err != nil || len(multiple.GPUs) != 2 || *multiple.GPUs[0].Utilization != 20 || *multiple.GPUs[1].Utilization != 30 {
		t.Fatalf("GPU adapters with phys_0 were merged: %+v %v", multiple.GPUs, err)
	}
}

func TestTargetDetectionNeverFallsBackToDesktop(t *testing.T) {
	for _, platform := range []string{"linux", "darwin", "windows", "unsupported"} {
		t.Run(platform, func(t *testing.T) {
			var commands []string
			c := New(func(ctx context.Context, command string) ([]byte, error) {
				commands = append(commands, command)
				if command == "uname -s" {
					switch platform {
					case "linux":
						return []byte("Linux\n"), nil
					case "darwin":
						return []byte("Darwin\n"), nil
					default:
						return nil, errors.New("uname unavailable")
					}
				}
				if platform == "windows" {
					return []byte("NETCATTY_WINDOWS"), nil
				}
				return nil, errors.New("PowerShell unavailable")
			}, "")
			err := c.detect(context.Background())
			if platform == "unsupported" {
				if err == nil || c.platform != "" {
					t.Fatal("unknown target fell back to client OS")
				}
			} else if err != nil || c.platform != platform {
				t.Fatalf("detection: %s %v", c.platform, err)
			}
			if len(commands) == 0 {
				t.Fatal("target was not probed")
			}
		})
	}
}

func TestLocalReadOnlyCollectionAndCancellation(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("unsupported runner")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := New(LocalExec, runtime.GOOS)
	s, err := c.Sample(ctx)
	if err != nil || s.Hostname == "" || s.Memory.Total == 0 {
		t.Fatalf("real local metrics: %+v %v", s, err)
	}
	time.Sleep(30 * time.Millisecond)
	s, err = c.Sample(ctx)
	if err != nil || s.CPU == nil {
		t.Fatalf("real second CPU sample: %+v %v", s, err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := c.Sample(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sample: %v", err)
	}
}

func TestPowerShellEncodingAndResponseBounds(t *testing.T) {
	script := "[Console]::Write('中文 😀')"
	command := PowerShell(script)
	encoded := command[strings.LastIndexByte(command, ' ')+1:]
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	words := make([]uint16, len(data)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	if string(utf16.Decode(words)) != script {
		t.Fatal("PowerShell script quoting/encoding changed")
	}
	c := New(func(context.Context, string) ([]byte, error) { return []byte(strings.Repeat("x", MaxOutput+1)), nil }, "linux")
	if _, err := c.Sample(context.Background()); err == nil {
		t.Fatal("unbounded output accepted")
	}
	if _, err := sections(strings.TrimSuffix(linuxFixture, "__NETCATTY_END__\n")); err == nil {
		t.Fatal("partial response accepted")
	}
}
