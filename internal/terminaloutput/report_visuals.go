package terminaloutput

import (
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ReportVisual adds structured data without changing the report's textual rows.
type ReportVisual interface{ reportVisual() }

type MemoryVisual struct {
	Total, Available, Used, Free string
	Fraction                     float64
	Swap, Scaled, Rounded, Empty bool
}

type UsageVisual struct {
	Fraction                  float64
	Compared, Subtotal, Total bool
}

type PingVisual struct {
	Sent, Received uint64
	Loss           float64
	LossText, RTT  string
	Details        string
}

type DiffVisual struct {
	Added, Removed uint64
	Scale          float64
	Binary, Stat   bool
}

type ServiceVisual struct {
	Unit, Description          string
	Load, Active, Sub          string
	FileState, Preset, Details string
}

func (MemoryVisual) reportVisual()  {}
func (UsageVisual) reportVisual()   {}
func (*PingVisual) reportVisual()   {}
func (DiffVisual) reportVisual()    {}
func (ServiceVisual) reportVisual() {}

var comparableSize = regexp.MustCompile(`^([0-9]+(?:[.,][0-9]+)?)([kKMGTPEZYRQ]?(?:iB?|B)?)$`)

func sizeValue(text string, base float64) (float64, bool) {
	fields := comparableSize.FindStringSubmatch(text)
	if fields == nil || fields[2] == "i" || fields[2] == "iB" {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(fields[1], ",", "."), 64)
	if err != nil {
		return 0, false
	}
	unit := fields[2]
	if len(unit) != 0 && unit != "B" {
		if strings.Contains(unit, "i") {
			base = 1024
		}
		power := strings.Index("KMGTPEZYRQ", strings.ToUpper(unit[:1])) + 1
		value *= math.Pow(base, float64(power))
	}
	return value, !math.IsInf(value, 0)
}

func memoryVisual(label string, columns, values []string, base float64) (MemoryVisual, bool) {
	v := MemoryVisual{Swap: label == "Swap"}
	if label != "Mem" && !v.Swap {
		return v, false
	}
	for i, value := range values {
		switch columns[i] {
		case "total":
			v.Total = value
		case "used":
			v.Used = value
		case "free":
			v.Free = value
		case "available":
			v.Available = value
		}
	}
	total, ok := sizeValue(v.Total, base)
	if !ok {
		return v, false
	}
	if v.Swap && total == 0 && v.Used != "" && v.Free != "" {
		v.Empty = true
		return v, true
	}
	partText := v.Available
	if v.Swap {
		partText = v.Used
	}
	part, ok := sizeValue(partText, base)
	if !ok || total == 0 || part > total {
		return v, false
	}
	v.Fraction = part / total
	v.Scaled = true
	v.Rounded = strings.ContainsAny(v.Total+partText, "kKMGTPEZYRQ.,")
	return v, true
}

// Avoid inferring a hierarchy across a symlink or a path from an unknown OS.
func usagePath(name string) string {
	if strings.Contains(name, `\`) || strings.HasPrefix(name, "//") {
		return ""
	}
	for component := range strings.SplitSeq(name, "/") {
		if component == ".." {
			return ""
		}
	}
	return path.Clean(name)
}

func addUsageComparisons(report *CommandReport, paths []string, options []commandOption) {
	sort.Strings(paths)
	base := float64(1024)
	if hasOption(options, "--si") {
		base = 1000
	}
	type group struct {
		count   int
		maximum float64
	}
	groups := make(map[string]group)
	values := make([]float64, len(report.Rows))
	valid := make([]bool, len(report.Rows))
	for i, row := range report.Rows {
		if row.Visual != nil {
			continue
		}
		name := usagePath(row.Text)
		if name == "" {
			continue
		}
		if hasUsageChildren(paths, name) {
			report.Rows[i].Visual = UsageVisual{Subtotal: true}
			continue
		}
		value, ok := sizeValue(row.Label, base)
		if !ok {
			continue
		}
		parent := path.Dir(name)
		g := groups[parent]
		g.count++
		g.maximum = max(g.maximum, value)
		groups[parent] = g
		values[i], valid[i] = value, true
	}
	for i, row := range report.Rows {
		if !valid[i] {
			continue
		}
		g := groups[path.Dir(usagePath(row.Text))]
		if g.count >= 2 && g.maximum > 0 {
			report.Rows[i].Visual = UsageVisual{Compared: true, Fraction: values[i] / g.maximum}
		}
	}
}

func hasUsageChildren(paths []string, name string) bool {
	if name == "." {
		return slices.ContainsFunc(paths, func(other string) bool {
			return other != "" && other != "." && !path.IsAbs(other)
		})
	}
	prefix := strings.TrimSuffix(name, "/") + "/"
	index := sort.SearchStrings(paths, prefix)
	for index < len(paths) && paths[index] == name {
		index++
	}
	return index < len(paths) && strings.HasPrefix(paths[index], prefix)
}

var pingCounts = regexp.MustCompile(`^([0-9]+) packets? transmitted,\s*([0-9]+) (?:packets? )?received,\s*((?:\+[^%,]*,\s*)*)([0-9]+(?:[.,][0-9]+)?)% packet loss(?:,\s*(.*))?$`)

func parsePingVisual(line string) *PingVisual {
	fields := pingCounts.FindStringSubmatch(line)
	if fields == nil {
		return nil
	}
	sent, sentErr := strconv.ParseUint(fields[1], 10, 64)
	received, receivedErr := strconv.ParseUint(fields[2], 10, 64)
	loss, lossErr := strconv.ParseFloat(strings.ReplaceAll(fields[4], ",", "."), 64)
	if sentErr != nil || receivedErr != nil || lossErr != nil || sent == 0 || received > sent || loss > 100 {
		return nil
	}
	details := strings.Trim(fields[3]+fields[5], " ,")
	return &PingVisual{Sent: sent, Received: received, Loss: loss / 100, LossText: fields[4] + "%", Details: details}
}

func systemUnitName(name string) bool {
	dot := strings.LastIndexByte(name, '.')
	return dot > 0 && !strings.ContainsAny(name, "/ \t") && containsField([]string{
		"service", "socket", "target", "device", "mount", "automount", "swap", "timer", "path", "slice", "scope",
	}, name[dot+1:])
}

func systemUnitText(text string) string {
	return strings.TrimLeft(strings.TrimLeft(text, "●○×◌"), " \t")
}

func systemStatusHeading(line string) bool {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return false
	}
	fields := splitColumns(systemUnitText(line), 2)
	return len(fields) > 0 && systemUnitName(fields[0])
}

func systemActive(state string) bool {
	return containsField([]string{"active", "inactive", "failed", "activating", "deactivating", "reloading", "maintenance", "refreshing"}, state)
}

func systemFileState(state string) bool {
	return containsField([]string{
		"enabled", "enabled-runtime", "linked", "linked-runtime", "alias", "masked", "masked-runtime",
		"static", "disabled", "indirect", "generated", "transient", "bad",
	}, state)
}

func parseServiceVisual(action, text string) (ServiceVisual, bool) {
	switch action {
	case "status":
		if active, found := strings.CutPrefix(text, "Active: "); found {
			fields := splitColumns(active, 2)
			if len(fields) == 0 || !systemActive(fields[0]) {
				return ServiceVisual{}, false
			}
			v := ServiceVisual{Active: fields[0]}
			if len(fields) == 2 {
				v.Details = fields[1]
				if rest, found := strings.CutPrefix(fields[1], "("); found {
					if sub, details, ok := strings.Cut(rest, ")"); ok {
						v.Sub, v.Details = sub, strings.TrimSpace(details)
					}
				}
			}
			return v, true
		}
		if loaded, found := strings.CutPrefix(text, "Loaded: "); found {
			_, fields, found := strings.Cut(loaded, "(")
			if found && strings.HasSuffix(fields, ")") {
				parts := strings.Split(strings.TrimSuffix(fields, ")"), ";")
				if len(parts) >= 2 && systemFileState(strings.TrimSpace(parts[1])) {
					return ServiceVisual{FileState: strings.TrimSpace(parts[1]), Details: text}, true
				}
			}
		}
	case "list-units":
		fields := splitColumns(systemUnitText(text), 5)
		if len(fields) >= 4 && systemUnitName(fields[0]) && systemActive(fields[2]) {
			v := ServiceVisual{Unit: fields[0], Load: fields[1], Active: fields[2], Sub: fields[3]}
			if len(fields) == 5 {
				v.Description = fields[4]
			}
			return v, true
		}
	case "list-unit-files":
		fields := strings.Fields(text)
		if (len(fields) == 2 || len(fields) == 3) && systemUnitName(fields[0]) && systemFileState(fields[1]) {
			v := ServiceVisual{Unit: fields[0], FileState: fields[1]}
			if len(fields) == 3 {
				v.Preset = fields[2]
			}
			return v, true
		}
	}
	return ServiceVisual{}, false
}
