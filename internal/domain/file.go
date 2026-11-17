package domain

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
)

// FileEntry is shared by the local and SFTP file browsers.
type FileEntry struct {
	Name, Path string
	Mode       os.FileMode
	Size       int64
	Modified   time.Time
}

type FileSort int

const (
	FileSortName FileSort = iota
	FileSortSize
	FileSortModified
)

// FileEntries returns a filtered, sorted copy. Directories stay first.
func FileEntries(entries []FileEntry, filter string, hidden bool, order FileSort) []FileEntry {
	out := make([]FileEntry, 0, len(entries))
	filter = strings.ToLower(filter)
	for _, entry := range entries {
		if !hidden && strings.HasPrefix(entry.Name, ".") {
			continue
		}
		if strings.Contains(strings.ToLower(entry.Name), filter) {
			out = append(out, entry)
		}
	}
	slices.SortStableFunc(out, func(a, b FileEntry) int {
		if a.Mode.IsDir() != b.Mode.IsDir() {
			if a.Mode.IsDir() {
				return -1
			}
			return 1
		}
		if order == FileSortSize && a.Size != b.Size {
			return cmp.Compare(b.Size, a.Size)
		}
		if order == FileSortModified && !a.Modified.Equal(b.Modified) {
			return b.Modified.Compare(a.Modified)
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return out
}

// ValidFileName accepts one portable path component, never a relative path.
func ValidFileName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.TrimSpace(name) == "" ||
		strings.ContainsAny(name, `/\:*?"<>|`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	return !(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9')
}
