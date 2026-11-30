package terminaloutput

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	terminalansi "github.com/charmbracelet/x/ansi"
)

const maxUtilityRows = 150

type DirectoryListing struct {
	Columns   string
	Entries   []DirectoryEntry
	Truncated bool
}

type DirectoryEntry struct {
	Mode, Owner, Group, Size, Modified, Name string
}

var (
	listingError = regexp.MustCompile(`(?mi)^[ \t]*(?:(?:[^ \t]+/)?ls|(?:[^ \t]+/)?(?:ba|z|da|fi|k)?sh|busybox|Get-ChildItem):[ \t]`)
	listingTotal = regexp.MustCompile(`^total[ \t]+[0-9]+$`)
	listingEntry = regexp.MustCompile(`^([-dlbcpsD][rwxstST-]{9}[+.@]?)[ \t]+[0-9]+[ \t]+(\S+)[ \t]+(\S+)[ \t]+([0-9]+(?:,[ \t]*[0-9]+)?)[ \t]+((?:[A-Za-z]{3}[ \t]+[0-9]{1,2}|[0-9]{4}-[0-9]{2}-[0-9]{2})[ \t]+(?:[0-9]{1,2}:[0-9]{2}|[0-9]{4})) (.+)$`)
)

func inspectLS(args []string, output string) *DirectoryListing {
	if strings.ContainsFunc(output, func(r rune) bool { return r < ' ' && r != '\t' && r != '\n' || r == '\x7f' }) ||
		listingError.MatchString(output) {
		return nil
	}
	switch strings.Join(args, " ") {
	case "", "-a":
		// Column boundaries are ambiguous when names contain spaces.
		// Keep the listing intact and expand any terminal tabs for layout.
		if !strings.ContainsRune(output, '\t') {
			return &DirectoryListing{Columns: output}
		}
		var text strings.Builder
		for index, line := range strings.Split(output, "\n") {
			if index != 0 {
				text.WriteByte('\n')
			}
			column := 0
			for index, part := range strings.Split(line, "\t") {
				if index != 0 {
					padding := 8 - column%8
					text.WriteString(strings.Repeat(" ", padding))
					column += padding
				}
				text.WriteString(part)
				column += terminalansi.StringWidth(part)
			}
		}
		return &DirectoryListing{Columns: text.String()}
	case "-l", "-al", "-la", "-a -l", "-l -a":
		result := &DirectoryListing{}
		for index, line := range strings.Split(output, "\n") {
			if index == 0 && listingTotal.MatchString(line) {
				continue
			}
			fields := listingEntry.FindStringSubmatch(line)
			if fields == nil {
				return nil
			}
			if len(result.Entries) == maxUtilityRows {
				result.Truncated = true
				continue
			}
			result.Entries = append(result.Entries, DirectoryEntry{
				Mode: fields[1], Owner: fields[2], Group: fields[3],
				Size: fields[4], Modified: fields[5], Name: fields[6],
			})
		}
		return result
	default:
		return nil
	}
}

type FilesystemUsage struct {
	Units     string
	Entries   []FilesystemUsageEntry
	Truncated bool
}

type FilesystemUsageEntry struct {
	Source, Mount, Total, Used, Available string
	Percent                               int
}

const dfQuantity = `-?[0-9]+(?:[.,][0-9]+)?(?:[a-zA-Z]{1,3})?`
const dfNumbers = `\s+(` + dfQuantity + `)\s+(` + dfQuantity + `)\s+(` + dfQuantity + `)\s+(-?[0-9]+)%`

var (
	dfRow      = regexp.MustCompile(`^(\S.*?)` + dfNumbers + `\s+(\S.*)$`)
	dfInodeRow = regexp.MustCompile(`^(\S.*?)` + dfNumbers + `\s+` + dfQuantity + `\s+` + dfQuantity + `\s+(?:-?[0-9]+%|-)\s+(\S.*)$`)
)

func inspectDF(args []string, output string) *FilesystemUsage {
	switch strings.Join(args, " ") {
	case "", "-h", "-P", "-k":
	default:
		return nil
	}
	header, body, _ := strings.Cut(output, "\n")
	fields := strings.Fields(header)
	if len(fields) < 7 || fields[0] != "Filesystem" || fields[2] != "Used" ||
		(fields[3] != "Available" && fields[3] != "Avail") ||
		(fields[4] != "Use%" && fields[4] != "Capacity") {
		return nil
	}
	rowPattern := dfRow
	switch {
	case slices.Equal(fields[5:], []string{"Mounted", "on"}):
	case slices.Equal(fields[5:], []string{"iused", "ifree", "%iused", "Mounted", "on"}):
		rowPattern = dfInodeRow
	default:
		return nil
	}
	result := &FilesystemUsage{}
	if fields[1] != "Size" {
		result.Units = fields[1]
	}
	for line := range strings.SplitSeq(body, "\n") {
		if line == "" {
			continue
		}
		values := rowPattern.FindStringSubmatch(line)
		if values == nil {
			return nil
		}
		percent, err := strconv.Atoi(values[5])
		if err != nil {
			return nil
		}
		if len(result.Entries) == maxUtilityRows {
			result.Truncated = true
			continue
		}
		result.Entries = append(result.Entries, FilesystemUsageEntry{
			Source: values[1], Mount: values[6], Total: values[2], Used: values[3], Available: values[4], Percent: percent,
		})
	}
	return result
}
