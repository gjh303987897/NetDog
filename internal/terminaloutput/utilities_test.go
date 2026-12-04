package terminaloutput

import "testing"

func utilityLens(command, output string) *Lens {
	if output != "" {
		output += "\r\n"
	}
	return InspectLens("dev$ " + command + "\r\n" + output + "dev$ ")
}

func TestDirectoryLens(t *testing.T) {
	empty := utilityLens("ls", "")
	if empty == nil || empty.Directory == nil || empty.Directory.Columns != "" {
		t.Fatalf("missing empty listing: %+v", empty)
	}
	columns := utilityLens("ls -a", ".\t..\t'.hidden file'  literal  spaces\r\n\x1b[34m目录\x1b[0m\tfile")
	want := ".       ..      '.hidden file'  literal  spaces\n目录    file"
	if columns == nil || columns.Directory == nil || columns.Directory.Columns != want {
		t.Fatalf("listing lost column or filename whitespace: %+v", columns)
	}
	output := "total 16\r\n" +
		"drwxr-xr-x@  9 admin staff   288 Nov  9 16:32 .\r\n" +
		"lrwxrwxrwx   1 admin staff    12 Oct 12  2025  archive link -> target with spaces\r\n" +
		"-rw-r--r--+  1 root  wheel  1000 2026-11-30 10:21 '.hidden file'"
	for _, command := range []string{"ls -l", "ls -al", "ls -la", "ls -a -l"} {
		got := utilityLens(command, output)
		if got == nil || got.Directory == nil || len(got.Directory.Entries) != 3 {
			t.Fatalf("%s: missing detailed listing: %+v", command, got)
		}
		rows := got.Directory.Entries
		if len(got.Directory.Totals) != 1 || got.Directory.Totals[0] != 0 ||
			rows[0].Line != 1 || rows[0].Mode != "drwxr-xr-x@" || rows[0].Links != "9" || rows[0].Owner != "admin" || rows[0].Group != "staff" ||
			rows[1].Modified != "Oct 12  2025" || rows[1].Name != " archive link -> target with spaces" ||
			rows[2].Name != "'.hidden file'" || rows[2].Size != "1000" {
			t.Fatalf("%s: incorrect listing: %+v", command, rows)
		}
	}
}

func TestFilesystemLens(t *testing.T) {
	const gnu = "Filesystem 1K-blocks Used Available Use% Mounted on\r\n" +
		"/dev/vda1    102400 98000   4400  96% /\r\n" +
		"server:/shared data 500 300 200 60% /Volumes/shared  data"
	for _, command := range []string{"df", "df -P", "df -k"} {
		got := utilityLens(command, gnu)
		if got == nil || got.Filesystems == nil || got.Filesystems.Units != "1K-blocks" || len(got.Filesystems.Entries) != 2 {
			t.Fatalf("%s: failed to parse file systems: %+v", command, got)
		}
		rows := got.Filesystems.Entries
		if rows[0].Percent != 96 || rows[0].Available != "4400" || rows[1].Mount != "/Volumes/shared  data" ||
			rows[1].Source != "server:/shared data" {
			t.Fatalf("%s: wrong row fields: %+v", command, rows)
		}
	}
	const mac = "Filesystem Size Used Avail Capacity iused ifree %iused Mounted on\r\n" +
		"/dev/disk3s1  230Gi  14Gi  130Gi  10%  355k  1.3G  0%  /"
	got := utilityLens("df -h", mac)
	if got == nil || got.Filesystems == nil || got.Filesystems.Units != "" || len(got.Filesystems.Entries) != 1 {
		t.Fatalf("failed to parse macOS df -h: %+v", got)
	}
	row := got.Filesystems.Entries[0]
	if row.Total != "230Gi" || row.Used != "14Gi" || row.Available != "130Gi" || row.Percent != 10 || row.Mount != "/" {
		t.Fatalf("wrong macOS fields: %+v", row)
	}
}

func TestUtilitiesKeepErrorsAndUnsupportedOutputRaw(t *testing.T) {
	for _, tc := range []struct{ command, output string }{
		{"ls", "ls: cannot open directory '.': Permission denied"},
		{"ls -a", "Get-ChildItem: Parameter name 'a' is ambiguous."},
		{"ls -al", "total 1\ninvalid listing"},
		{"ls -a | cat", "one two"},
		{"df --output=unknown", "df: option --output: field 'unknown' unknown"},
		{"df", "df: cannot read table of mounted file systems"},
		{"df", "Filesystem 1K-blocks Used Available Use% Mounted on\n/dev/vda1 1 1 0 100% /\ndf: /share: Stale file handle"},
	} {
		if got := utilityLens(tc.command, tc.output); got != nil {
			t.Errorf("%q formatted an unsupported result: %+v", tc.command, got)
		}
	}
	if got := InspectLens("dev$ df\r\nFilesystem 1K-blocks Used Available Use% Mounted on"); got != nil {
		t.Fatal("an unfinished command was formatted")
	}
}
