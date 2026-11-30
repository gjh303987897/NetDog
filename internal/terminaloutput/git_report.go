package terminaloutput

import (
	"regexp"
	"strconv"
	"strings"
)

func inspectGitReport(command string, args []string, output string) *CommandReport {
	if !readableOutput(output) || commandError("git", output) {
		return nil
	}
	switch command {
	case "diff":
		options, _, ok := parseOptions(args, "U:wbp", "--cached --staged --stat? --numstat --name-only --name-status --check --patch --no-patch --unified= --ignore-all-space --ignore-space-change --color? --no-color --no-index --diff-filter= --find-renames? --relative? --binary")
		if !ok {
			return nil
		}
		for index := len(options) - 1; index >= 0; index-- {
			switch options[index].name {
			case "--stat", "--numstat", "--name-only", "--name-status", "--check", "--no-patch":
				return gitDiffSummary(options[index].name, output)
			case "-p", "--patch":
				return patchReport(output)
			}
		}
		return patchReport(output)
	case "log":
		for index, arg := range args {
			if arg == "--" {
				break
			}
			if strings.HasPrefix(arg, "-") && unsigned(arg[1:]) {
				args = append(append(append([]string{}, args[:index]...), "-n", arg[1:]), args[index+1:]...)
				break
			}
		}
		options, _, ok := parseOptions(args, "n:p", "--max-count= --oneline --decorate? --no-decorate --graph --all --branches? --tags? --remotes? --since= --after= --until= --before= --author= --committer= --grep= --stat? --no-merges --merges --first-parent --date= --reverse --follow --color? --no-color --abbrev-commit --no-abbrev-commit")
		if !ok {
			return nil
		}
		return gitLogReport(output, hasOption(options, "--oneline"))
	}
	return nil
}

var gitCount = regexp.MustCompile(`^([0-9]+|-)\t([0-9]+|-)\t(.+)$`)
var gitStatusField = regexp.MustCompile(`^[ACDMRTUXB][0-9]{0,3}\t.+$`)
var gitCommit = regexp.MustCompile(`^[ |*/\\_.-]*(?:commit )?([0-9a-f]{7,64})(?:[ \t].*)?$`)

func gitDiffSummary(mode, output string) *CommandReport {
	report := &CommandReport{}
	if output == "" {
		return report
	}
	var maximum float64
	for line := range strings.SplitSeq(output, "\n") {
		row := ReportRow{Text: line}
		switch mode {
		case "--stat":
			if !strings.Contains(line, "|") && !strings.Contains(line, " changed") {
				return nil
			}
			if strings.Contains(line, "|") {
				row.Visual = DiffVisual{Stat: true}
			} else {
				row.Tone = ReportAccent
			}
		case "--numstat":
			fields := gitCount.FindStringSubmatch(line)
			if fields == nil {
				return nil
			}
			row.Label, row.Text = "+"+fields[1]+" / -"+fields[2], fields[3]
			if fields[1] == "-" && fields[2] == "-" {
				row.Visual = DiffVisual{Binary: true}
			} else if added, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				if removed, err := strconv.ParseUint(fields[2], 10, 64); err == nil {
					row.Visual = DiffVisual{Added: added, Removed: removed}
					maximum = max(maximum, float64(added)+float64(removed))
				}
			}
		case "--name-status":
			if !gitStatusField.MatchString(line) {
				return nil
			}
			row.Label, row.Text, _ = strings.Cut(line, "\t")
		case "--check":
			row.Tone = ReportWarning
		}
		report.add(row)
	}
	if mode == "--numstat" {
		for i := range report.Rows {
			if visual, ok := report.Rows[i].Visual.(DiffVisual); ok && !visual.Binary {
				visual.Scale = maximum
				report.Rows[i].Visual = visual
			}
		}
	}
	return report
}

func gitLogReport(output string, oneline bool) *CommandReport {
	report := &CommandReport{}
	if output == "" {
		return report
	}
	commits := false
	for line := range strings.SplitSeq(output, "\n") {
		if line == "" {
			continue
		}
		row := ReportRow{Text: line}
		if gitCommit.MatchString(line) && (oneline || strings.Contains(line, "commit ")) {
			commits, row.Tone = true, ReportAccent
		}
		report.add(row)
	}
	if !commits {
		return nil
	}
	return report
}
