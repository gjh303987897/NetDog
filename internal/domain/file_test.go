package domain

import (
	"os"
	"slices"
	"testing"
	"time"
)

func TestFileEntryFilteringAndSorting(t *testing.T) {
	entries := []FileEntry{
		{Name: "z.txt", Size: 10, Modified: time.Unix(4, 0)},
		{Name: ".secret", Size: 100},
		{Name: "中文目录", Mode: os.ModeDir},
		{Name: "Alpha.txt", Size: 20},
	}
	names := func(entries []FileEntry) []string {
		out := []string{}
		for _, e := range entries {
			out = append(out, e.Name)
		}
		return out
	}
	for _, tc := range []struct {
		sort   FileSort
		filter string
		hidden bool
		want   []string
	}{
		{FileSortName, "", false, []string{"中文目录", "Alpha.txt", "z.txt"}},
		{FileSortSize, "", true, []string{"中文目录", ".secret", "Alpha.txt", "z.txt"}},
		{FileSortModified, "", false, []string{"中文目录", "z.txt", "Alpha.txt"}},
		{FileSortName, "ALPHA", false, []string{"Alpha.txt"}},
	} {
		if got := names(FileEntries(entries, tc.filter, tc.hidden, tc.sort)); !slices.Equal(got, tc.want) {
			t.Fatalf("sort=%v filter=%q: %v", tc.sort, tc.filter, got)
		}
	}
	if entries[0].Name != "z.txt" {
		t.Fatal("sorting modified the source entries")
	}
}

func TestPortableFileNames(t *testing.T) {
	for _, name := range []string{"中文.txt", ".env", "hello world", "normal", "COM10.txt"} {
		if !ValidFileName(name) {
			t.Errorf("rejected %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "../outside", `..\outside`, "nul.txt", "LPT1", "trailing.", " ", "x\x1by", "a:b"} {
		if ValidFileName(name) {
			t.Errorf("accepted %q", name)
		}
	}
}
