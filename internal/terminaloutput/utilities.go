package terminaloutput

import (
	"regexp"
	"strconv"
	"strings"

	terminalansi "github.com/charmbracelet/x/ansi"
)

const maxUtilityRows = 150

const quantity = `-?[0-9]+(?:[.,][0-9]+)?(?:[a-zA-Z]{1,4})?`
const listingMode = `[-dlbcpsDw?][rwxstST?-]{9}[+.@]?`
const listingSize = `(?:` + quantity + `|[0-9]+,[ \t]*[0-9]+)`
const listingTime = `(?:[[:alpha:]]{3}[ \t]+[0-9]{1,2}(?:[ \t]+[0-9]{4})?|[0-9]{4}-[0-9]{2}-[0-9]{2})[ \t]+(?:[0-9]{1,2}:[0-9]{2}(?::[0-9]{2}(?:\.[0-9]+)?)?(?:[ \t][+-][0-9]{4})?|[0-9]{4})`

var (
	listingTotal  = regexp.MustCompile(`^total[ \t]+` + quantity + `$`)
	listingEntry  = regexp.MustCompile(`^(` + listingMode + `)[ \t]+([0-9]+)[ \t]+(\S+)[ \t]+(\S+)[ \t]+(` + listingSize + `)[ \t]+(` + listingTime + `) (.+)$`)
	listingPrefix = regexp.MustCompile(`^(?:[ \t]*` + quantity + `)[ \t]+`)
)

type DirectoryListing struct {
	Columns   string
	Entries   []DirectoryEntry
	Totals    []int // output line numbers occupied by "total" lines
	Truncated bool
}

type DirectoryEntry struct {
	Mode, Links, Owner, Group, Size, Modified, Name string
	Heading, Inode, Blocks                          string
	Line                                            int
}

func inspectLS(args []string, output string) *DirectoryListing {
	options, paths, ok := parseOptions(args, "aAl1CdRhnisFptsSrGkHLfUXuc", "--all --almost-all --directory --recursive --human-readable --numeric-uid-gid --inode --size --classify? --file-type --indicator-style= --sort= --reverse --time= --time-style= --full-time --color? --format= --group-directories-first --dereference")
	if !ok || !readableOutput(output) || commandError("ls", output) || commandError("Get-ChildItem", output) {
		return nil
	}
	long := false
	for _, option := range options {
		switch option.name {
		case "-l", "-n", "--numeric-uid-gid", "--full-time":
			long = true
		case "-C":
			long = false
		case "--format":
			long = option.value == "long" || option.value == "verbose"
		}
	}
	result := &DirectoryListing{}
	if !long {
		lines := strings.Split(output, "\n")
		if len(lines) > maxUtilityRows {
			result.Truncated = true
			lines = lines[:maxUtilityRows]
		}
		result.Columns = expandTerminalTabs(lines)
		return result
	}
	groups := len(paths) > 1 || hasOption(options, "-R", "--recursive")
	inode := hasOption(options, "-i", "--inode")
	blocks := hasOption(options, "-s", "--size")
	sectionStart := true
	lineIndex := -1
	for line := range strings.SplitSeq(output, "\n") {
		lineIndex++
		if line == "" {
			sectionStart = true
			continue
		}
		entry := DirectoryEntry{Line: lineIndex}
		if sectionStart && groups && len(line) > 1 && strings.HasSuffix(line, ":") && !strings.ContainsAny(line[:1], " \t") {
			entry.Heading = strings.TrimSuffix(line, ":")
		} else if sectionStart && listingTotal.MatchString(line) {
			if len(result.Entries) < maxUtilityRows {
				result.Totals = append(result.Totals, lineIndex)
			}
			sectionStart = false
			continue
		} else {
			if inode {
				entry.Inode, line = takeListingPrefix(line)
				if entry.Inode == "" {
					return nil
				}
			}
			if blocks {
				entry.Blocks, line = takeListingPrefix(line)
				if entry.Blocks == "" {
					return nil
				}
			}
			fields := listingEntry.FindStringSubmatch(line)
			if fields == nil {
				return nil
			}
			entry.Mode, entry.Links, entry.Owner, entry.Group = fields[1], fields[2], fields[3], fields[4]
			entry.Size, entry.Modified, entry.Name = fields[5], fields[6], fields[7]
			sectionStart = false
		}
		if len(result.Entries) == maxUtilityRows {
			result.Truncated = true
			continue
		}
		result.Entries = append(result.Entries, entry)
	}
	return result
}

func takeListingPrefix(line string) (string, string) {
	prefix := listingPrefix.FindString(line)
	return strings.TrimSpace(prefix), line[len(prefix):]
}

func expandTerminalTabs(lines []string) string {
	var text strings.Builder
	for index, line := range lines {
		if index != 0 {
			text.WriteByte('\n')
		}
		if !strings.ContainsRune(line, '\t') {
			text.WriteString(line)
			continue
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
	return text.String()
}

type FilesystemUsage struct {
	Units     string
	Entries   []FilesystemUsageEntry
	Columns   []string
	Table     string
	Truncated bool
}

type FilesystemUsageEntry struct {
	Source, Mount, Type, Total, Used, Available string
	Inodes, InodesUsed, InodesFree              string
	Percent, InodePercent                       int
	HasPercent, HasInodePercent                 bool
	Fields                                      []string
}

// Headers are interpreted independently of the command flags: BSD df can
// report blocks and inodes together and GNU --output can omit or reorder both.
func dfColumn(label string) (kind, pattern string) {
	switch label {
	case "Filesystem":
		return "source", `\S(?:.*?\S)?`
	case "Mounted on", "Mounted", "Target":
		return "mount", `\S(?:.*?\S)?`
	case "File":
		return "file", `\S(?:.*?\S)?`
	case "Type":
		return "type", `\S+`
	case "Used":
		return "used", quantity
	case "Available", "Avail":
		return "avail", quantity
	case "Use%", "Capacity":
		return "pcent", `-?[0-9]+%`
	case "Inodes":
		return "itotal", quantity
	case "IUsed", "iused":
		return "iused", quantity
	case "IFree", "ifree":
		return "iavail", quantity
	case "IUse%", "%iused", "%IUsed":
		return "ipcent", `-?[0-9]+%`
	case "Size", "Blocks", "1024-blocks", "512-blocks":
		return "size", quantity
	}
	if strings.HasSuffix(label, "-blocks") && blockHeader.MatchString(label) {
		return "size", quantity
	}
	return "", ""
}

var blockHeader = regexp.MustCompile(`^[0-9]+[A-Za-z]{0,3}-blocks$`)

func inspectDF(args []string, output string) *FilesystemUsage {
	options, _, ok := parseOptions(args, "ahHkPmTt:x:B:il", "--all --human-readable --si --portability --print-type --type= --exclude-type= --block-size= --inodes --total --local --output?")
	if !ok || !readableOutput(output) || commandError("df", output) {
		return nil
	}
	header, body, _ := strings.Cut(output, "\n")
	fields := strings.Fields(strings.ReplaceAll(strings.Join(strings.Fields(header), " "), "Mounted on", "Mounted_on"))
	if len(fields) == 0 || len(fields) > 12 {
		return nil
	}
	result := &FilesystemUsage{}
	keys := make([]string, 0, len(fields))
	patterns := make([]string, 0, len(fields))
	seen := make(map[string]bool)
	for _, label := range fields {
		label = strings.ReplaceAll(label, "_", " ")
		key, pattern := dfColumn(label)
		if key == "" || seen[key] {
			return nil
		}
		seen[key] = true
		keys = append(keys, key)
		result.Columns = append(result.Columns, label)
		if key == "size" && label != "Size" {
			result.Units = label
		}
		if key != "source" && key != "mount" && key != "file" {
			pattern = `(?:` + pattern + `|-)`
		}
		patterns = append(patterns, "("+pattern+")")
	}
	if !hasOption(options, "--output") && (!seen["source"] || !seen["mount"] || !seen["pcent"] && !seen["ipcent"]) {
		return nil
	}
	if hasOption(options, "--output") && adjacentPathColumns(keys) {
		// GNU permits arbitrary column order. Adjacent paths can both contain
		// whitespace, so keep those tables aligned instead of guessing a split.
		lines := strings.Split(body, "\n")
		if len(lines) > maxUtilityRows {
			result.Truncated = true
			lines = lines[:maxUtilityRows]
		}
		result.Table = expandTerminalTabs(append([]string{header}, lines...))
		return result
	}
	pattern := regexp.MustCompile(`^[ \t]*` + strings.Join(patterns, `[ \t]+`) + `[ \t]*$`)
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		values := pattern.FindStringSubmatch(line)
		if values == nil {
			return nil
		}
		var entry FilesystemUsageEntry
		for index, key := range keys {
			value := values[index+1]
			switch key {
			case "source":
				entry.Source = value
			case "mount":
				entry.Mount = value
			case "type":
				entry.Type = value
			case "size":
				entry.Total = value
			case "used":
				entry.Used = value
			case "avail":
				entry.Available = value
			case "pcent":
				entry.Percent, entry.HasPercent = filesystemPercent(value)
			case "ipcent":
				entry.InodePercent, entry.HasInodePercent = filesystemPercent(value)
			case "itotal":
				entry.Inodes = value
			case "iused":
				entry.InodesUsed = value
			case "iavail":
				entry.InodesFree = value
			}
		}
		if hasOption(options, "--output") {
			entry.Fields = values[1:]
		}
		if len(result.Entries) == maxUtilityRows {
			result.Truncated = true
			continue
		}
		result.Entries = append(result.Entries, entry)
	}
	return result
}

func adjacentPathColumns(keys []string) bool {
	isPath := func(key string) bool { return key == "source" || key == "mount" || key == "file" }
	for index := 1; index < len(keys); index++ {
		if isPath(keys[index]) && isPath(keys[index-1]) {
			return true
		}
	}
	return false
}

func filesystemPercent(value string) (int, bool) {
	percent, err := strconv.Atoi(strings.TrimSuffix(value, "%"))
	return percent, err == nil
}
