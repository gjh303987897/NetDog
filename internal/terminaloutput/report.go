package terminaloutput

import (
	"regexp"
	"strconv"
	"strings"
)

type ReportTone uint8

const (
	ReportNormal ReportTone = iota
	ReportMuted
	ReportAccent
	ReportAdded
	ReportRemoved
	ReportWarning
)

type ReportRow struct {
	Heading, Label, Text string
	Tone                 ReportTone
}

type CommandReport struct {
	Columns []string
	Rows    []ReportRow
	Total   int
}

func (r *CommandReport) add(row ReportRow) {
	r.Total++
	if len(r.Rows) < maxUtilityRows {
		r.Rows = append(r.Rows, row)
	}
}

func commandError(name, output string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimLeft(line, " \t")
		prefix, _, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		if index := strings.LastIndexByte(prefix, '/'); index >= 0 {
			prefix = prefix[index+1:]
		}
		switch prefix {
		case name, "bash", "zsh", "sh", "dash", "fish", "ksh", "busybox", "fatal", "error":
			return true
		}
	}
	return false
}

func inspectReport(name string, args []string, output string) *CommandReport {
	if !readableOutput(output) || commandError(name, output) {
		return nil
	}
	switch name {
	case "du":
		return inspectDU(args, output)
	case "find":
		return inspectFind(args, output)
	case "grep":
		return inspectGrep(args, output)
	case "ps":
		return inspectPS(args, output)
	case "ss":
		return inspectSS(args, output)
	case "stat":
		return inspectStat(args, output)
	case "tree":
		return inspectTree(args, output)
	case "lsblk", "findmnt":
		return inspectMountTable(name, args, output)
	case "tar":
		return inspectTar(args, output)
	case "diff":
		return inspectDiff(args, output)
	case "wc":
		return inspectWC(args, output)
	case "uniq":
		return inspectUniq(args, output)
	case "lsof":
		return inspectLsof(args, output)
	case "free":
		return inspectFree(args, output)
	case "uptime":
		return inspectUptime(args, output)
	case "ip":
		return inspectIP(args, output)
	case "ping", "ping6":
		return inspectPing(args, output)
	case "dig":
		return inspectDig(args, output)
	case "curl":
		return inspectCurl(args, output)
	case "systemctl":
		return inspectSystemctl(args, output)
	case "journalctl":
		return inspectJournal(args, output)
	}
	return nil
}

var usageRow = regexp.MustCompile(`^(` + quantity + `)(?:\t| +)(.+)$`)

func inspectDU(args []string, output string) *CommandReport {
	options, _, ok := parseOptions(args, "hkmsacxd:B:bHLPS", "--human-readable --si --summarize --all --total --one-file-system --max-depth= --apparent-size --exclude= --block-size= --bytes --dereference --count-links --separate-dirs")
	if !ok || output == "" {
		return nil
	}
	report := &CommandReport{}
	for line := range strings.SplitSeq(output, "\n") {
		fields := usageRow.FindStringSubmatch(line)
		if fields == nil {
			return nil
		}
		row := ReportRow{Label: fields[1], Text: fields[2]}
		if fields[2] == "total" && hasOption(options, "-c", "--total") {
			row.Tone = ReportAccent
		}
		report.add(row)
	}
	return report
}

var findDetailedRow = regexp.MustCompile(`^[ \t]*([0-9]+)[ \t]+([0-9]+)[ \t]+` + listingMode + `[ \t]+[0-9]+[ \t]+\S+[ \t]+\S+[ \t]+` + listingSize + `[ \t]+` + listingTime + ` .+$`)

func inspectFind(args []string, output string) *CommandReport {
	// Find expressions are not ordinary option lists. Consume predicate
	// operands so a quoted pattern such as '-print0' is only a pattern.
	started, detailed, plain := false, false, false
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "-H", "-L", "-P":
			if started {
				return nil
			}
		case "-name", "-iname", "-path", "-ipath", "-type", "-xtype", "-size", "-mtime", "-mmin", "-newer", "-user", "-group", "-perm", "-maxdepth", "-mindepth", "-regex", "-iregex":
			started = true
			index++
			if index == len(args) {
				return nil
			}
		case "-xdev", "-mount", "-prune", "-depth", "-empty", "-true", "-false", "-and", "-or", "-not", "-a", "-o", "(", ")", "!", ",":
			started = true
		case "-ls":
			started, detailed = true, true
		case "-print":
			started, plain = true, true
		default:
			if started || strings.HasPrefix(args[index], "-") {
				return nil
			}
		}
	}
	if detailed && plain {
		return nil
	}
	report := &CommandReport{}
	if output == "" {
		return report
	}
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			return nil
		}
		row := ReportRow{Text: line}
		if detailed {
			if !findDetailedRow.MatchString(line) {
				return nil
			}
			fields := splitColumns(line, 3)
			row.Label, row.Text = fields[0], fields[1]+"  "+fields[2]
		}
		report.add(row)
	}
	return report
}

// Preserve ordinary colons in paths by looking for a numeric line prefix.
// When the file prefix is indeterminate, keep the original line verbatim.
var grepNumber = regexp.MustCompile(`^(.+?)([:\-])([0-9]+)([:\-])(.*)$`)
var grepLine = regexp.MustCompile(`^([0-9]+)([:\-])(.*)$`)
var grepCount = regexp.MustCompile(`^(?:(.+):)?([0-9]+)$`)

func inspectGrep(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "rRinHhwxvEFe:f:m:A:B:C:oclLIPaG", "--recursive --dereference-recursive --ignore-case --line-number --with-filename --no-filename --word-regexp --line-regexp --invert-match --extended-regexp --fixed-strings --basic-regexp --perl-regexp --regexp= --file= --max-count= --after-context= --before-context= --context= --only-matching --count --files-with-matches --files-without-match --include= --exclude= --exclude-dir= --exclude-from= --color? --colour? --text --binary-files=")
	if !ok || len(operands) == 0 && !hasOption(options, "-e", "-f", "--regexp", "--file") {
		return nil
	}
	report := &CommandReport{}
	if output == "" {
		return report
	}
	numbered := hasOption(options, "-n", "--line-number")
	context := hasOption(options, "-A", "-B", "-C", "--after-context", "--before-context", "--context")
	count := hasOption(options, "-c", "--count")
	files := hasOption(options, "-l", "-L", "--files-with-matches", "--files-without-match")
	group := ""
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(line, "Binary file ") || strings.HasPrefix(line, "grep: ") {
			return nil
		}
		row := ReportRow{Text: line}
		switch {
		case files:
			if line == "" {
				return nil
			}
		case count:
			fields := grepCount.FindStringSubmatch(line)
			if fields == nil {
				return nil
			}
			row.Text, row.Label = fields[1], fields[2]
		case context && line == "--":
			row.Tone = ReportMuted
		case numbered:
			if fields := grepLine.FindStringSubmatch(line); fields != nil && !hasOption(options, "-H", "--with-filename") {
				row.Label, row.Text = fields[1], fields[3]
				if fields[2] == "-" {
					row.Tone = ReportMuted
				}
			} else if fields := grepNumber.FindStringSubmatch(line); fields != nil && fields[2] == fields[4] && !hasOption(options, "-h", "--no-filename") {
				row.Label, row.Text = fields[3], fields[5]
				if group != fields[1] {
					group, row.Heading = fields[1], fields[1]
				}
				if fields[2] == "-" {
					row.Tone = ReportMuted
				}
			}
		}
		report.add(row)
	}
	return report
}

func inspectPS(args []string, output string) *CommandReport {
	if len(args) != 0 && (args[0] == "aux" || args[0] == "ax" || args[0] == "axu" || args[0] == "ef") {
		args = args[1:]
	}
	options, operands, ok := parseOptions(args, "eAfFlwWHp:u:U:o:g:G:t:C:", "--sort= --forest --pid= --ppid= --user= --format= --width= --cols= --columns=")
	if !ok || len(operands) != 0 {
		return nil
	}
	format := optionValue(options, "-o", "--format")
	// Validate the data using the PID, or the first known column for a
	// custom view. The final column can contain the whole command line.
	header, body, _ := strings.Cut(output, "\n")
	columns := strings.Fields(header)
	if format != "" && strings.Contains(format, "=") {
		return nil // Arbitrarily renamed and suppressed headers are ambiguous.
	}
	if len(columns) == 0 || !containsField(columns, "PID") && format == "" {
		return nil
	}
	return tableReport(columns, body, true)
}

func inspectSS(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "alntuxp46Hsw", "--all --listening --numeric --tcp --udp --unix --processes --ipv4 --ipv6 --no-header --summary --raw")
	if !ok {
		return nil
	}
	if len(operands) > 0 {
		filter := strings.Fields(operands[0])
		if len(filter) == 0 || !containsField([]string{"state", "exclude", "src", "dst", "sport", "dport", "dev"}, filter[0]) && !strings.HasPrefix(filter[0], "(") {
			return nil
		}
	}
	report := &CommandReport{}
	if hasOption(options, "-s", "--summary") {
		if !strings.HasPrefix(output, "Total:") {
			return nil
		}
		for line := range strings.SplitSeq(output, "\n") {
			if line != "" {
				report.add(ReportRow{Text: line})
			}
		}
		return report
	}
	noHeader := hasOption(options, "-H", "--no-header")
	header, body, _ := strings.Cut(output, "\n")
	if noHeader {
		body = output
	} else if !strings.Contains(header, "Recv-Q") || !strings.Contains(header, "Send-Q") || !strings.Contains(header, "Local Address") {
		return nil
	}
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := splitColumns(line, 8)
		queue := 0
		for queue < 2 && queue < len(fields) && !unsigned(fields[queue]) {
			queue++
		}
		if len(fields) < queue+4 || !unsigned(fields[queue]) || !unsigned(fields[queue+1]) {
			return nil
		}
		row := ReportRow{Text: strings.TrimSpace(line)}
		if queue > 0 {
			row.Label = strings.Join(fields[:queue], " · ")
			row.Text = splitColumns(line, queue+1)[queue]
		}
		report.add(row)
	}
	return report
}

func unsigned(text string) bool {
	_, err := strconv.ParseUint(text, 10, 64)
	return err == nil
}

func containsField(fields []string, name string) bool {
	for _, field := range fields {
		if field == name {
			return true
		}
	}
	return false
}

// splitColumns preserves whitespace within a final free-text cell.
func splitColumns(line string, count int) []string {
	var fields []string
	for len(fields)+1 < count {
		line = strings.TrimLeft(line, " \t")
		if line == "" {
			return fields
		}
		end := strings.IndexAny(line, " \t")
		if end < 0 {
			return append(fields, line)
		}
		fields = append(fields, line[:end])
		line = line[end:]
	}
	if line = strings.TrimSpace(line); line != "" {
		fields = append(fields, line)
	}
	return fields
}

func tableReport(columns []string, body string, parseCommand bool) *CommandReport {
	report := &CommandReport{}
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var fields []string
		if parseCommand {
			fields = splitTableRow(line, columns)
		} else {
			fields = splitColumns(line, len(columns))
		}
		if len(fields) != len(columns) {
			return nil
		}
		var details []string
		for index, field := range fields {
			if columns[index] == "PID" && !unsigned(field) {
				return nil
			}
			details = append(details, columns[index]+" "+field)
		}
		report.add(ReportRow{Text: strings.Join(details, "  ·  ")})
	}
	return report
}

func splitTableRow(line string, columns []string) []string {
	// Some custom ps formats position the command before a numeric column.
	// Read the known suffix from right to left so arguments keep their spaces.
	for index, column := range columns {
		if !containsField([]string{"ARGS", "CMD", "COMMAND", "COMM"}, column) || index == len(columns)-1 {
			continue
		}
		fields := splitColumns(line, index+1)
		if len(fields) != index+1 {
			return nil
		}
		freeText := fields[index]
		fields = append(fields, make([]string, len(columns)-len(fields))...)
		for tail := len(fields) - 1; tail > index; tail-- {
			freeText = strings.TrimRight(freeText, " \t")
			end := strings.LastIndexAny(freeText, " \t")
			if end < 0 {
				return nil
			}
			fields[tail], freeText = freeText[end+1:], freeText[:end]
		}
		fields[index] = strings.TrimRight(freeText, " \t")
		return fields
	}
	return splitColumns(line, len(columns))
}
