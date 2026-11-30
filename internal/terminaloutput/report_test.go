package terminaloutput

import (
	"strings"
	"testing"
)

func TestExpandedDirectoryAndFilesystemOptions(t *testing.T) {
	ls := utilityLens(`ls -lahisS -R -- "/path with spaces"`, "/path with spaces:\n"+
		"total 9K\n 100 4.0K -rw-r--r-- 1 alice staff 4.0K Nov 30 09:12 big file\n\n"+
		"/path with spaces/sub dir:\n 200 0 drwxr-xr-x 2 alice staff  32 2026-11-30 08:00 .")
	if ls == nil || ls.Directory == nil || len(ls.Directory.Entries) != 4 {
		t.Fatalf("missing recursive long listing: %+v", ls)
	}
	fields := ls.Directory.Entries
	if fields[0].Heading != "/path with spaces" || fields[1].Name != "big file" || fields[1].Inode != "100" || fields[1].Blocks != "4.0K" ||
		fields[1].Size != "4.0K" || fields[2].Heading != "/path with spaces/sub dir" {
		t.Fatalf("incorrect long listing: %+v", fields)
	}
	custom := utilityLens(`df -h --output=target,pcent,iused,ipcent,size '/path with spaces'`, "Mounted on Use% IUsed IUse% Size\n/with spaces 71% 12k 4% 144G")
	if custom == nil || custom.Filesystems == nil || len(custom.Filesystems.Entries) != 1 {
		t.Fatalf("missing custom df report: %+v", custom)
	}
	entry := custom.Filesystems.Entries[0]
	if entry.Mount != "/with spaces" || !entry.HasPercent || entry.Percent != 71 || !entry.HasInodePercent || entry.InodePercent != 4 || entry.Total != "144G" || entry.Fields[2] != "12k" {
		t.Fatalf("incorrect custom df row: %+v", entry)
	}
	gnu := utilityLens("df -hi /var", "Filesystem Inodes IUsed IFree IUse% Mounted on\n/dev/sda 7.3M 348K 7.0M 5% /var")
	if gnu == nil || gnu.Filesystems.Entries[0].InodePercent != 5 || gnu.Filesystems.Entries[0].HasPercent {
		t.Fatalf("mistook inode usage for block usage: %+v", gnu)
	}
	paths := utilityLens("df --output=source,target /var", "Filesystem    Mounted on\nserver:/a b   /mnt/c d")
	if paths == nil || !strings.Contains(paths.Filesystems.Table, "server:/a b   /mnt/c d") || len(paths.Filesystems.Entries) != 0 {
		t.Fatalf("ambiguous paths lost their original spacing: %+v", paths)
	}
}

func TestCommandReportExamples(t *testing.T) {
	for _, example := range []struct {
		command, output string
		row             ReportRow
	}{
		{`du -hx -d1 --exclude='*.tmp' "/var/log dir"`, "32M\t/var/log dir", ReportRow{Label: "32M", Text: "/var/log dir"}},
		{`find '/base dir' \( -iname '*.log' -o -name 'app config' \) -print`, "/base dir/app config", ReportRow{Text: "/base dir/app config"}},
		{"find . -name 'z' -ls", "  172   4 -rw-r--r-- 1 admin staff 1024 Nov 30 09:12 ./a b", ReportRow{Label: "172", Text: "4  -rw-r--r-- 1 admin staff 1024 Nov 30 09:12 ./a b"}},
		{"grep -rin -C 2 --exclude-dir=cache 'time out' logs/", "logs/a b-6-before\nlogs/a b:7:time out\n--\nlogs/b:1:time out", ReportRow{Heading: "logs/a b", Label: "6", Text: "before", Tone: ReportMuted}},
		{"grep -nH -F 'a=b' data", "data:12:a=b:  19", ReportRow{Heading: "data", Label: "12", Text: "a=b:  19"}},
		{"grep -rc 'warning' .", "./a b:12", ReportRow{Label: "12", Text: "./a b"}},
		{"ps -eo pid,ppid,comm --forest", " PID PPID COMMAND\n 2 0 kthreadd\n 3 2  \\_ worker child", ReportRow{Text: "PID 2  ·  PPID 0  ·  COMMAND kthreadd"}},
		{"ps -o args,pid", "COMMAND              PID\nworker --file a b    215", ReportRow{Text: "COMMAND worker --file a b  ·  PID 215"}},
		{"ss -Hltpn 'sport = :443'", "LISTEN 0 128 [::]:443 [::]:* users:((\"nginx\",pid=221,fd=2))", ReportRow{Label: "LISTEN", Text: "0 128 [::]:443 [::]:* users:((\"nginx\",pid=221,fd=2))"}},
		{"stat -L 'a b'", "  File: a b\n  Size: 3    Blocks: 8\nAccess: (0644/-rw-r--r--)", ReportRow{Heading: "a b"}},
		{"stat -f '%N %z' 'a b'", "a b 3", ReportRow{Text: "a b 3"}},
		{"tree -a -L 1 -I '*.tmp' --dirsfirst", ".\n├── a b\n└── c\n\n1 directory, 1 file", ReportRow{Heading: "."}},
		{"lsblk -f", "NAME FSTYPE UUID MOUNTPOINTS\nvda              \n└─vda1 ext4 X /var\n              /mount", ReportRow{Heading: "NAME FSTYPE UUID MOUNTPOINTS", Text: "vda"}},
		{"findmnt -T '/mount here' -o SOURCE,TARGET", "SOURCE     TARGET\n/dev/sda1  /mount here", ReportRow{Heading: "SOURCE     TARGET", Text: "/dev/sda1  /mount here"}},
		{"tar -tzvf 'some files.tar.gz'", "-rw-r--r-- admin/staff 3 2026-11-30 09:12 a b", ReportRow{Text: "-rw-r--r-- admin/staff 3 2026-11-30 09:12 a b"}},
		{"diff -U2 -- 'a b' 'a c'", "--- a b\n+++ a c\n@@ -1 +1 @@\n-before\n+after", ReportRow{Text: "--- a b", Tone: ReportAccent}},
		{"wc -lw -- 'a b' c", " 1 2 a b\n 3 4 c\n 4 6 total", ReportRow{Label: "a b", Text: "1  /  2"}},
		{"uniq -ci -- 'a b'", "      4  leading space", ReportRow{Label: "4", Text: " leading space"}},
		{"lsof -nP -iTCP:443", "COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME\nnginx 442 root 5u IPv6 172 0t0 TCP [::]:443 (LISTEN)", ReportRow{Heading: "nginx · PID 442", Text: "USER root  ·  FD 5u  ·  TYPE IPv6  ·  DEVICE 172  ·  SIZE/OFF 0t0  ·  NODE TCP  ·  NAME [::]:443 (LISTEN)"}},
		{"free -hw --si", "total used free shared buffers cache available\nMem: 14G 4G 2G 1G 1G 1G 10G\nSwap: 1G 0B 1G", ReportRow{Heading: "Mem", Text: "total 14G  ·  used 4G  ·  free 2G  ·  shared 1G  ·  buffers 1G  ·  cache 1G  ·  available 10G"}},
		{"uptime -s", "2026-11-30 01:02:03", ReportRow{Text: "2026-11-30 01:02:03", Tone: ReportAccent}},
		{"ip -br -6 addr show dev eth0 scope global", "eth0 UP 2001:db8::1/64", ReportRow{Label: "eth0", Text: "UP 2001:db8::1/64"}},
		{"ping -nc 2 -q example.com", "--- example.com ping statistics ---\n2 packets transmitted, 2 received, 0% packet loss, time 200ms", ReportRow{Heading: "--- example.com ping statistics ---"}},
		{"dig @192.0.2.1 -p 53 example.com AAAA +short", "2001:db8::1", ReportRow{Text: "2001:db8::1"}},
		{"curl -sSIL --http2 --max-time 5 https://example.com", "HTTP/1.1 301 Moved Permanently\nLocation: https://example.com/new\n\nHTTP/2 200\ncontent-length: 5", ReportRow{Heading: "HTTP/1.1 301 Moved Permanently"}},
		{"git diff --cached --numstat -- 'a b'", "1\t2\ta b", ReportRow{Label: "+1 / -2", Text: "a b"}},
		{"git log --oneline --all --graph -2 --author='A B'", "* a1b2c3d (HEAD -> main) message\n| * b1c2d3e previous", ReportRow{Text: "* a1b2c3d (HEAD -> main) message", Tone: ReportAccent}},
		{"systemctl --user --type=service --state=failed --no-pager list-units", "UNIT LOAD ACTIVE SUB DESCRIPTION\n● test.service loaded failed failed Test Service", ReportRow{Text: "UNIT LOAD ACTIVE SUB DESCRIPTION", Tone: ReportAccent}},
		{"journalctl -b -n 20 -u demo.service --no-pager -o short-iso", "2026-11-30T01:02:03+0000 node demo[42]: ready", ReportRow{Label: "2026-11-30T01:02:03+0000", Text: "node demo[42]: ready"}},
	} {
		t.Run(example.command, func(t *testing.T) {
			lens := utilityLens(example.command, example.output)
			if lens == nil || lens.Report == nil || len(lens.Report.Rows) == 0 {
				t.Fatalf("command was not formatted: %+v", lens)
			}
			row := lens.Report.Rows[0]
			row.Visual = nil
			if row != example.row {
				t.Fatalf("first report row = %+v, want %+v", row, example.row)
			}
		})
	}
}

func TestReportsKeepUnsupportedOrAmbiguousResultsRaw(t *testing.T) {
	for _, entry := range []struct{ command, output string }{
		{"find . -print0", "./a\x00./b\x00"},
		{"find . -exec echo '{}' \\;", "not a path"},
		{"find . -printf '%p\\n'", "./a"},
		{"find missing -print", "find: ‘missing’: No such file or directory"},
		{"du -h /secret", "du: cannot read directory '/secret': Permission denied\n0\t/secret"},
		{"grep -riz -F 'a' .", "./a:a\x00"},
		{"grep -r needle . | head", "file:needle"},
		{"ls -l \"$(other)\"", "a"},
		{"ls -a && pwd", "a"},
		{"ls -l /tmp > file", ""},
		{"ps -o format=", "unstructured output"},
		{"ss -j", "[{\"status\":\"listen\"}]"},
		{"tar -xvf a.tar", "a b"},
		{"stat -c 'surprise' a", "surprise"},
		{"ip link set eth0 up", ""},
		{"curl https://example.com", "HTTP/2 200"},
		{"journalctl -f", "Nov 30 15:02:13 server example[50]: message"},
		{"systemctl restart service", ""},
		{"systemctl status missing.service", "Unit missing.service could not be found."},
		{"git log --format=%H", "abcdef00"},
		{"git diff -z --name-only", "a\x00"},
	} {
		if got := utilityLens(entry.command, entry.output); got != nil {
			t.Errorf("%q unexpectedly formatted: %+v", entry.command, got)
		}
	}
	for _, command := range []string{"grep -rin needle path", "find . -name absent -print", "diff -u same same", "git diff --stat"} {
		if got := utilityLens(command, ""); got == nil || got.Report == nil || got.Report.Total != 0 {
			t.Errorf("%q lost a valid empty result: %+v", command, got)
		}
	}
}

func TestReportBoundsAndCompletion(t *testing.T) {
	out := strings.Repeat("1K\t./one\n", maxUtilityRows) + "2K\t./two"
	lens := utilityLens("du -ah .", out)
	if lens == nil || lens.Report == nil || len(lens.Report.Rows) != maxUtilityRows || lens.Report.Total != maxUtilityRows+1 {
		t.Fatalf("incorrect rendering limit: %+v", lens)
	}
	if lens = utilityLens("grep needle file", strings.Repeat("a", MaxSnapshot)); lens != nil {
		t.Fatal("oversized terminal snapshot was formatted")
	}
	if lens = InspectLens("dev$ find . -print\n./a\n"); lens != nil {
		t.Fatal("command was formatted before the shell prompt returned")
	}
}
