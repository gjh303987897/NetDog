package terminaloutput

import (
	"regexp"
	"strings"
)

func inspectLsof(args []string, output string) *CommandReport {
	// -i can have an attached selector but does not consume the next word.
	normalized := make([]string, 0, len(args))
	for _, arg := range args {
		if rest, found := strings.CutPrefix(arg, "-i"); found && rest != "" {
			arg = "-i"
		}
		normalized = append(normalized, arg)
	}
	_, _, ok := parseOptions(normalized, "nPp:u:c:iaslRt", "")
	if !ok {
		return nil
	}
	if output == "" {
		return &CommandReport{}
	}
	header, body, _ := strings.Cut(output, "\n")
	columns := strings.Fields(header)
	if len(columns) < 3 || columns[0] != "COMMAND" || columns[1] != "PID" {
		return nil
	}
	report := tableReport(columns, body, false)
	if report != nil {
		previous := ""
		for index := range report.Rows {
			row := &report.Rows[index]
			parts := strings.SplitN(row.Text, "  ·  ", 3)
			if len(parts) == 3 {
				key := strings.TrimPrefix(parts[0], "COMMAND ") + " · " + parts[1]
				if key != previous {
					row.Heading, previous = key, key
				}
				row.Text = parts[2]
			}
		}
	}
	return report
}

func inspectFree(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "bhkmgtwolv", "--bytes --human --kibi --mebi --gibi --tebi --pebi --kilo --mega --giga --tera --peta --si --wide --total --lohi")
	if !ok || len(operands) > 0 {
		return nil
	}
	header, body, _ := strings.Cut(output, "\n")
	columns := strings.Fields(header)
	if len(columns) < 3 || columns[0] != "total" || columns[1] != "used" || columns[2] != "free" {
		return nil
	}
	report := &CommandReport{}
	base := float64(1024)
	if hasOption(options, "--si") {
		base = 1000
	}
	for line := range strings.SplitSeq(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || !strings.HasSuffix(fields[0], ":") {
			return nil
		}
		label := strings.TrimSuffix(fields[0], ":")
		if !containsField([]string{"Mem", "Swap", "Total", "Low", "High"}, label) || len(fields) > len(columns)+1 {
			return nil
		}
		var details []string
		for index, field := range fields[1:] {
			if !quantityText.MatchString(field) {
				return nil
			}
			details = append(details, columns[index]+" "+field)
		}
		row := ReportRow{Heading: label, Text: strings.Join(details, "  ·  ")}
		if visual, ok := memoryVisual(label, columns, fields[1:], base); ok {
			row.Visual = visual
		}
		report.add(row)
	}
	if report.Total == 0 {
		return nil
	}
	return report
}

var quantityText = regexp.MustCompile(`^` + quantity + `$`)
var bootTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}$`)

func inspectUptime(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "ps", "--pretty --since")
	if !ok || len(operands) != 0 {
		return nil
	}
	line := strings.TrimSpace(output)
	if strings.ContainsRune(line, '\n') {
		return nil
	}
	report := &CommandReport{}
	switch {
	case hasOption(options, "-s", "--since"):
		if !bootTime.MatchString(line) {
			return nil
		}
		report.add(ReportRow{Text: line, Tone: ReportAccent})
	case hasOption(options, "-p", "--pretty"):
		if !strings.HasPrefix(line, "up ") {
			return nil
		}
		report.add(ReportRow{Text: line, Tone: ReportAccent})
	default:
		before, after, found := strings.Cut(line, "load average")
		if !found || !strings.Contains(before, " up ") {
			return nil
		}
		report.add(ReportRow{Text: strings.Trim(strings.TrimSpace(before), ",")})
		report.add(ReportRow{Text: "load average" + after, Tone: ReportAccent})
	}
	return report
}

func inspectIP(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "46obrcds", "--brief --oneline --color? --details --statistics --family= --resolve --human-readable")
	if !ok || len(operands) == 0 {
		return nil
	}
	var action string
	if len(operands) > 1 {
		action = operands[1]
	}
	switch operands[0] {
	case "a", "addr", "address", "l", "link", "r", "route", "n", "neigh", "neighbor", "neighbour":
	default:
		return nil
	}
	if action != "" && !containsField([]string{"show", "list", "get", "dev", "scope", "table", "to", "from", "type", "vrf", "proto", "master", "up"}, action) {
		return nil
	}
	if action == "get" && !containsField([]string{"r", "route"}, operands[0]) {
		return nil
	}
	report := &CommandReport{}
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		row := ReportRow{Text: line}
		if hasOption(options, "-b", "--brief") || containsField([]string{"route", "r", "neigh", "n", "neighbor", "neighbour"}, operands[0]) {
			fields := splitColumns(line, 2)
			if len(fields) == 2 {
				row.Label, row.Text = fields[0], fields[1]
			}
		} else if line[0] != ' ' && line[0] != '\t' {
			row.Heading, row.Text = line, ""
		}
		report.add(row)
	}
	return report
}

func inspectPing(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "46nc:i:s:qt:W:w:I:Dv", "")
	if !ok || len(operands) != 1 || !hasOption(options, "-c") || !unsigned(optionValue(options, "-c")) {
		return nil
	}
	report := &CommandReport{}
	summary := false
	var packetStats *PingVisual
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			continue
		}
		row := ReportRow{Text: line}
		switch {
		case strings.HasPrefix(line, "--- ") && strings.Contains(line, "ping statistics"):
			row.Heading, row.Text = line, ""
		case strings.Contains(line, " transmitted,") && strings.Contains(line, "packet loss"):
			summary, row.Tone = true, ReportAccent
			packetStats = parsePingVisual(line)
			if packetStats != nil {
				row.Visual = packetStats
				report.Summary = &row
				continue
			}
		case strings.HasPrefix(line, "rtt "), strings.HasPrefix(line, "round-trip "):
			if packetStats != nil && packetStats.RTT == "" {
				packetStats.RTT = line
				continue
			}
			row.Tone = ReportAccent
		case strings.Contains(line, "Unreachable"), strings.Contains(line, "timeout"):
			row.Tone = ReportWarning
		}
		report.add(row)
	}
	if !summary {
		return nil
	}
	return report
}

func inspectDig(args []string, output string) *CommandReport {
	_, operands, ok := parseOptions(args, "46x:p:b:c:q:t:", "")
	if !ok {
		return nil
	}
	short, answerOnly := false, false
	for _, arg := range operands {
		if !strings.HasPrefix(arg, "+") {
			continue
		}
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "+short":
			short = true
		case "+noall":
			answerOnly = true
		case "+answer", "+tcp", "+notcp", "+comments", "+nocomments", "+stats", "+nostats", "+authority", "+additional", "+question", "+dnssec", "+time", "+tries", "+trace":
		default:
			return nil
		}
	}
	if output == "" && !short && !answerOnly {
		return nil
	}
	report := &CommandReport{}
	section := ""
	known := short || answerOnly
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			continue
		}
		if strings.Contains(line, "no servers could be reached") || strings.Contains(line, "communications error") || strings.Contains(line, "connection timed out") {
			return nil
		}
		if strings.HasPrefix(line, ";;") && strings.HasSuffix(line, " SECTION:") {
			section, known = strings.TrimSpace(strings.TrimPrefix(line, ";;")), true
			continue
		}
		if strings.HasPrefix(line, ";; ->>HEADER<<-") {
			known = true
		}
		row := ReportRow{Heading: section, Text: line}
		section = ""
		if strings.Contains(line, "status:") || strings.HasPrefix(line, ";; Query time:") {
			row.Tone = ReportAccent
		}
		report.add(row)
	}
	if !known {
		return nil
	}
	return report
}

var httpStatus = regexp.MustCompile(`^HTTP/(?:1\.[01]|2(?:\.0)?|3(?:\.0)?) ([1-5][0-9]{2})(?:[ \t].*)?$`)
var httpField = regexp.MustCompile("^[!#$%&'*+.^_~0-9A-Za-z`|\\-]+:")

func inspectCurl(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "ILsSH:A:u:b:kfvX:e:", "--head --location --location-trusted --silent --show-error --header= --connect-timeout= --max-time= --http1.0 --http1.1 --http2 --http2-prior-knowledge --http3 --user-agent= --user= --insecure --fail --request= --url= --compressed --max-redirs=")
	if !ok || len(operands) == 0 && !hasOption(options, "--url") || !hasOption(options, "-I", "--head") || hasOption(options, "-v", "-X", "--request") {
		return nil
	}
	report := &CommandReport{}
	for line := range strings.SplitSeq(output, "\n") {
		switch {
		case line == "":
		case httpStatus.MatchString(line):
			report.add(ReportRow{Heading: line})
		case report.Total > 0 && httpField.MatchString(line):
			label, text, _ := strings.Cut(line, ":")
			report.add(ReportRow{Label: label, Text: strings.TrimLeft(text, " \t")})
		default:
			return nil
		}
	}
	if report.Total == 0 {
		return nil
	}
	return report
}

func inspectSystemctl(args []string, output string) *CommandReport {
	_, operands, ok := parseOptions(args, "t:aln:qh", "--type= --state= --failed --all --user --system --no-pager --no-legend --full --plain --lines= --quiet")
	if !ok {
		return nil
	}
	action := "list-units"
	if len(operands) != 0 {
		action = operands[0]
	}
	if !containsField([]string{"status", "list-units", "list-unit-files"}, action) || output == "" && action == "status" {
		return nil
	}
	report := &CommandReport{}
	recognized := false
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		row := ReportRow{Text: line}
		text := strings.TrimSpace(line)
		switch {
		case action == "status" && systemStatusHeading(line):
			row.Heading, row.Text, recognized = text, "", true
		case strings.HasPrefix(text, "Unit ") && strings.Contains(text, "could not be found"):
			return nil
		case strings.HasPrefix(text, "UNIT ") || strings.HasPrefix(text, "UNIT FILE "):
			row.Tone, recognized = ReportAccent, true
		case strings.HasSuffix(text, "unit files listed.") || strings.HasSuffix(text, "units listed."):
			recognized = true
		}
		if visual, ok := parseServiceVisual(action, text); ok {
			row.Visual, recognized = visual, true
		}
		report.add(row)
	}
	if report.Total != 0 && !recognized {
		return nil
	}
	return report
}

var journalTime = regexp.MustCompile(`^([A-Z][a-z]{2} +[0-9]{1,2} [0-9:.]+|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+(?:[+-][0-9]{4}|Z)?)[ \t]+(.*)$`)

func inspectJournal(args []string, output string) *CommandReport {
	options, operands, ok := parseOptions(args, "u:b?n?p:ko:S:U:qarx", "--unit= --boot? --lines? --priority= --dmesg --since= --until= --user --no-pager --output= --quiet --all --reverse --utc --no-hostname")
	if !ok {
		return nil
	}
	for _, operand := range operands {
		if !strings.Contains(operand, "=") {
			return nil
		}
	}
	mode := optionValue(options, "-o", "--output")
	switch mode {
	case "", "short", "short-iso", "short-precise", "cat":
	default:
		return nil
	}
	if strings.Contains(output, "No journal files were found") || strings.Contains(output, "Failed to open") {
		return nil
	}
	report := &CommandReport{}
	for line := range strings.SplitSeq(output, "\n") {
		if line == "-- No entries --" || line == "" && output == "" {
			continue
		}
		row := ReportRow{Text: line}
		if strings.HasPrefix(line, "-- Boot ") || strings.HasPrefix(line, "-- Journal ") {
			row.Heading, row.Text = line, ""
		} else if mode != "cat" {
			if fields := journalTime.FindStringSubmatch(line); fields != nil {
				row.Label, row.Text = fields[1], fields[2]
			}
		}
		report.add(row)
	}
	return report
}
