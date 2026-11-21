package dockerps

import (
	"fmt"
	"strings"

	"netcatty/sdk/plugin"
)

func Call(method string, params map[string]any) (any, error) {
	if method == "view.get" {
		return plugin.Node{Type: "text", Text: "docker ps"}, nil
	}
	if method != "terminal.snapshot" {
		return nil, fmt.Errorf("unsupported method %q", method)
	}
	snapshot, _ := params["text"].(string)
	command, output, complete := plugin.CompletedTerminalCommand(snapshot)
	args := strings.Fields(command)
	if !complete || len(args) < 2 || args[0] != "docker" {
		return nil, nil
	}
	switch {
	case args[1] == "ps":
		args = args[2:]
	case len(args) >= 3 && args[1] == "container" && (args[2] == "ls" || args[2] == "list" || args[2] == "ps"):
		args = args[3:]
	default:
		return nil, nil
	}
	for _, option := range args {
		switch option {
		case "-a", "--all", "--no-trunc":
		default:
			return nil, nil
		}
	}
	containers, count, ok := readTable(output)
	if !ok {
		return nil, nil
	}
	return plugin.NewTerminalLens(snapshot, containerView(containers, count, params["locale"] == "zh-Hans")), nil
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

func containerView(rows []container, count int, chinese bool) plugin.Node {
	empty, summary, ports, limited := "No containers listed.", "Containers: %d", "Ports: %s", "Showing the first 100 containers."
	if chinese {
		empty, summary, ports, limited = "没有列出的容器。", "容器数：%d", "端口：%s", "显示前 100 个容器。"
	}
	view := plugin.Node{Type: "column"}
	add := func(text string) {
		view.Children = append(view.Children, plugin.Node{Type: "text", Text: text})
	}
	if count == 0 {
		add(empty)
		return view
	}
	add(fmt.Sprintf(summary, count))
	for _, row := range rows {
		detail := row.name + " · " + row.status + "\n" + row.image + " · " + row.id
		if row.ports != "" {
			detail += "\n" + fmt.Sprintf(ports, row.ports)
		}
		add(detail)
	}
	if len(rows) < count {
		add(limited)
	}
	return view
}
