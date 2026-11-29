package terminaloutput

import (
	"strings"

	"netdog/internal/i18n"
)

func dockerPS(args []string, output string) []i18n.Message {
	switch {
	case args[0] == "ps":
		args = args[1:]
	case len(args) >= 2 && args[0] == "container" && (args[1] == "ls" || args[1] == "list" || args[1] == "ps"):
		args = args[2:]
	default:
		return nil
	}
	for _, option := range args {
		switch option {
		case "-a", "--all", "--no-trunc":
		default:
			return nil
		}
	}
	containers, count, ok := readTable(output)
	if !ok {
		return nil
	}
	return containerRows(containers, count)
}

type container struct {
	id, image, status, ports, name string
}

const maxContainers = 100

func readTable(output string) ([]container, int, bool) {
	header, body, _ := strings.Cut(output, "\n")
	header = strings.TrimRight(header, " \t")
	columns := []string{"CONTAINER ID", "IMAGE", "COMMAND", "CREATED", "STATUS", "PORTS", "NAMES"}
	starts := make([]int, len(columns))
	end := 0
	for i, column := range columns {
		pos := strings.Index(header[end:], column)
		if pos < 0 || strings.TrimSpace(header[end:end+pos]) != "" {
			return nil, 0, false
		}
		starts[i] = end + pos
		end = starts[i] + len(column)
	}
	if end != len(header) {
		return nil, 0, false
	}
	var result []container
	count := 0
	for line := range strings.Lines(body) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cells := []rune(strings.TrimSuffix(line, "\n"))
		if len(cells) <= starts[6] {
			return nil, 0, false
		}
		field := func(i int) string {
			end := len(cells)
			if i+1 < len(starts) {
				end = starts[i+1]
			}
			return strings.TrimSpace(string(cells[starts[i]:end]))
		}
		row := container{field(0), field(1), field(4), field(5), field(6)}
		if !containerID(row.id) || row.image == "" || row.status == "" || row.name == "" {
			return nil, 0, false
		}
		if count < maxContainers {
			result = append(result, row)
		}
		count++
	}
	return result, count, true
}

func containerID(id string) bool {
	if len(id) != 12 && len(id) != 64 {
		return false
	}
	for _, char := range id {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return false
		}
	}
	return true
}

func containerRows(containers []container, count int) []i18n.Message {
	if count == 0 {
		return []i18n.Message{i18n.M("No containers listed.")}
	}
	rows := []i18n.Message{i18n.M("Containers: %d", count)}
	for _, row := range containers {
		detail := row.name + " · " + row.status + "\n" + row.image + " · " + row.id
		if row.ports == "" {
			rows = append(rows, i18n.M("%s", detail))
		} else {
			rows = append(rows, i18n.M("%s\nPorts: %s", detail, row.ports))
		}
	}
	if len(containers) < count {
		rows = append(rows, i18n.M("Showing the first 100 containers."))
	}
	return rows
}
