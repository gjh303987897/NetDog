package terminaloutput

import (
	"regexp"
	"strings"
)

func inspectStat(args []string, output string) *CommandReport {
	options, paths, ok := parseOptions(args, "Lftc:xl", "--dereference --file-system --terse --format= --printf=")
	if !ok || len(paths) == 0 || output == "" {
		return nil
	}
	if hasOption(options, "--printf") {
		return nil
	}
	format := optionValue(options, "-c", "--format")
	if hasOption(options, "-c", "--format") {
		switch format {
		case "%n", "%s", "%n %s", "%s %n", "%n: %s", "%n : %s", "%a %n", "%n %y", "%N", "%y", "%F", "%a", "%i":
			return lineReport(output, false)
		default:
			return nil
		}
	}
	// stat -f is a filesystem report on GNU and a format operand on BSD.
	if hasOption(options, "-f") && len(paths) > 1 {
		switch paths[0] {
		case "%N", "%z", "%N %z", "%N: %z", "%z %N", "%Sp %N", "%N %Sm", "%i":
			return lineReport(output, false)
		}
	}
	report := &CommandReport{}
	known := false
	for line := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		row := ReportRow{Text: trimmed}
		if name, yes := strings.CutPrefix(trimmed, "File: "); yes {
			known = true
			row.Heading, row.Text = strings.TrimSpace(name), ""
		} else if key, value, yes := strings.Cut(trimmed, ":"); yes && containsField([]string{"Size", "Device", "Inode", "Access", "Modify", "Change", "Birth", "ID", "Block size", "Blocks", "Inodes", "Links", "Mode"}, key) {
			known = true
			row.Label, row.Text = key, strings.TrimSpace(value)
		} else if fields := strings.Fields(trimmed); len(fields) >= 5 && (unsigned(fields[0]) || unsigned(fields[1])) {
			known = true
		}
		if row.Text != "" || row.Heading != "" {
			report.add(row)
		}
	}
	if !known && !hasOption(options, "-l") {
		return nil
	}
	return report
}

var treeSummary = regexp.MustCompile(`^[0-9]+ director(?:y|ies)(?:, [0-9]+ files?)?$`)

func inspectTree(args []string, output string) *CommandReport {
	_, _, ok := parseOptions(args, "adL:I:P:fbpshDFlCr", "--dirsfirst --filesfirst --prune --noreport --du --matchdirs --ignore-case --filelimit= --sort=")
	if !ok || output == "" {
		return nil
	}
	report := &CommandReport{}
	root := true
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			root = true
			continue
		}
		if strings.Contains(line, "[error opening dir]") {
			return nil
		}
		row := ReportRow{Text: line}
		switch {
		case treeSummary.MatchString(line):
			row.Tone = ReportAccent
		case root:
			row.Heading, row.Text = line, ""
		}
		root = false
		report.add(row)
	}
	return report
}

func inspectMountTable(name string, args []string, output string) *CommandReport {
	var options []commandOption
	var ok bool
	if name == "lsblk" {
		options, _, ok = parseOptions(args, "fbdlpo:OanrTm", "--fs --bytes --nodeps --list --paths --output= --output-all --all --noheadings --raw --tree? --ascii --perms")
	} else {
		options, _, ok = parseOptions(args, "lnDo:S:M:T:t:O:rsauv", "--list --noheadings --df --output= --source= --mountpoint= --target= --types= --options= --fstab --raw --ascii --submounts --all --first-only")
	}
	if !ok {
		return nil
	}
	header, body, _ := strings.Cut(output, "\n")
	if hasOption(options, "-n", "--noheadings") {
		columns := optionValue(options, "-o", "--output")
		if columns == "" {
			columns = "TARGET,SOURCE,FSTYPE,OPTIONS"
			if hasOption(options, "-D", "--df") {
				columns = "SOURCE,FSTYPE,SIZE,USED,AVAIL,USE%,TARGET"
			}
		}
		if strings.HasPrefix(columns, "+") {
			return lineReport(output, true)
		}
		header, body = strings.ReplaceAll(columns, ",", " · "), output
	} else {
		if output == "" && name == "findmnt" {
			return &CommandReport{}
		}
		columns := strings.Fields(header)
		if len(columns) == 0 || !containsField(columns, "NAME") && !containsField(columns, "TARGET") && !containsField(columns, "SOURCE") && !hasOption(options, "-o", "--output") {
			return nil
		}
	}
	// Both commands can print vacant cells, multiline mountpoints and tree
	// branches. Preserve aligned rows rather than inventing column values.
	report := &CommandReport{}
	for _, line := range strings.Split(expandTerminalTabs(strings.Split(body, "\n")), "\n") {
		if strings.TrimSpace(line) != "" {
			row := ReportRow{Text: strings.TrimRight(line, " \t")}
			if report.Total == 0 {
				row.Heading = strings.TrimSpace(header)
			}
			report.add(row)
		}
	}
	return report
}

func inspectTar(args []string, output string) *CommandReport {
	if len(args) != 0 && !strings.HasPrefix(args[0], "-") && strings.ContainsRune(args[0], 't') {
		args = append([]string{"-" + args[0]}, args[1:]...)
	}
	options, _, ok := parseOptions(args, "tvf:zjJZa", "--list --verbose --file= --gzip --bzip2 --xz --zstd --auto-compress --wildcards --anchored --exclude=")
	if !ok || !hasOption(options, "-t", "--list") || !hasOption(options, "-f", "--file") {
		return nil
	}
	return lineReport(output, true)
}

var diffRange = regexp.MustCompile(`^[0-9]+(?:,[0-9]+)?[acd][0-9]+(?:,[0-9]+)?$`)

func inspectDiff(args []string, output string) *CommandReport {
	_, operands, ok := parseOptions(args, "uU:cC:rNqwbBiaEZW:st", "--unified? --context? --recursive --new-file --brief --ignore-all-space --ignore-space-change --ignore-blank-lines --ignore-case --ignore-tab-expansion --ignore-trailing-space --text --strip-trailing-cr --report-identical-files --exclude= --label= --color?")
	if !ok || len(operands) != 2 {
		return nil
	}
	return patchReport(output)
}

func patchReport(output string) *CommandReport {
	report := &CommandReport{}
	if output == "" {
		return report
	}
	valid := false
	contextFormat := false
	expectNewFile := false
	for line := range strings.SplitSeq(output, "\n") {
		row := ReportRow{Text: line}
		switch {
		case strings.HasPrefix(line, "diff "), strings.HasPrefix(line, "Only in "), strings.HasPrefix(line, "Files "), strings.HasPrefix(line, "Binary files "), strings.HasPrefix(line, "Common subdirectories: "):
			row.Heading, row.Text, valid = line, "", true
			if strings.HasPrefix(line, "diff --git ") {
				row.Visual = DiffVisual{Stat: true}
			}
			contextFormat = false
		case strings.HasPrefix(line, "***************"), strings.HasPrefix(line, "*** "):
			row.Tone, valid, contextFormat = ReportAccent, true, true
		case strings.HasPrefix(line, "+++ ") && expectNewFile:
			row.Tone, expectNewFile = ReportAccent, false
		case strings.HasPrefix(line, "--- ") && (!valid || contextFormat || strings.HasPrefix(line, "--- a/") || line == "--- /dev/null"):
			row.Tone, valid, expectNewFile = ReportAccent, true, !contextFormat
		case strings.HasPrefix(line, "@@"), diffRange.MatchString(line):
			row.Tone, valid = ReportAccent, true
		case strings.HasPrefix(line, "+"), strings.HasPrefix(line, "> "):
			row.Tone = ReportAdded
		case strings.HasPrefix(line, "-"), strings.HasPrefix(line, "< "):
			row.Tone = ReportRemoved
		case contextFormat && strings.HasPrefix(line, "! "):
			row.Tone = ReportWarning
		}
		report.add(row)
	}
	if !valid {
		return nil
	}
	return report
}

func inspectWC(args []string, output string) *CommandReport {
	options, _, ok := parseOptions(args, "lwcmL", "--lines --words --bytes --chars --max-line-length --total=")
	if !ok || output == "" {
		return nil
	}
	labels := []string{}
	for _, spec := range []struct{ letter, long, label string }{
		{"-l", "--lines", "Lines"}, {"-w", "--words", "Words"}, {"-m", "--chars", "Characters"},
		{"-c", "--bytes", "Bytes"}, {"-L", "--max-line-length", "Maximum line length"},
	} {
		if hasOption(options, spec.letter, spec.long) {
			labels = append(labels, spec.label)
		}
	}
	if len(labels) == 0 {
		labels = []string{"Lines", "Words", "Bytes"}
	}
	report := &CommandReport{}
	for line := range strings.SplitSeq(output, "\n") {
		fields := splitColumns(line, len(labels)+1)
		if len(fields) < len(labels) {
			return nil
		}
		var text []string
		for _, field := range fields[:len(labels)] {
			if !unsigned(field) {
				return nil
			}
			text = append(text, field)
		}
		row := ReportRow{Text: strings.Join(text, "  /  ")}
		if len(fields) > len(labels) {
			row.Label = fields[len(labels)]
		}
		report.add(row)
	}
	report.Columns = labels
	return report
}

var uniqCount = regexp.MustCompile(`^[ \t]*([0-9]+) (.*)$`)

func inspectUniq(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "cduif:s:w:D", "--count --repeated --unique --ignore-case --skip-fields= --skip-chars= --check-chars= --all-repeated?")
	if !ok || len(operands) > 2 || len(operands) == 2 && operands[1] != "-" {
		return nil
	}
	if !hasOption(options, "-c", "--count") {
		return lineReport(output, true)
	}
	report := &CommandReport{}
	if output == "" {
		return report
	}
	for line := range strings.SplitSeq(output, "\n") {
		fields := uniqCount.FindStringSubmatch(line)
		if fields == nil {
			return nil
		}
		report.add(ReportRow{Label: fields[1], Text: fields[2]})
	}
	return report
}

func lineReport(output string, allowEmpty bool) *CommandReport {
	if output == "" && !allowEmpty {
		return nil
	}
	report := &CommandReport{}
	if output != "" {
		for line := range strings.SplitSeq(output, "\n") {
			report.add(ReportRow{Text: line})
		}
	}
	return report
}
