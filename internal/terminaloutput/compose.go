package terminaloutput

import (
	"slices"
	"strconv"
	"strings"
)

type ComposePSResult struct {
	Services []ComposeService
	Total    int
}

type ComposeService struct {
	Name       string
	Containers []ComposeContainer
}

type ComposeContainer struct {
	Name, Image, Status, Ports string
	State                      ComposeContainerState
}

type ComposeContainerState uint8

const (
	ComposeStatusNormal ComposeContainerState = iota
	ComposeStatusRestarting
	ComposeStatusUnhealthy
	ComposeStatusFailedExit
	ComposeStatusNormalExit
)

func dockerComposePS(args []string, output string) *ComposePSResult {
	if len(args) != 3 || args[0] != "compose" || args[1] != "ps" || (args[2] != "-a" && args[2] != "--all") {
		return nil
	}
	header, body, _ := strings.Cut(output, "\n")
	starts := composeColumnStarts(header)
	if starts == nil {
		return nil
	}
	result := &ComposePSResult{}
	services := make(map[string]int)
	for line := range strings.Lines(body) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		container, service, ok := readComposeContainer(strings.TrimSuffix(line, "\n"), starts)
		if !ok {
			return nil
		}
		result.Total++
		if result.Total > maxContainers {
			continue
		}
		index, exists := services[service]
		if !exists {
			index = len(result.Services)
			services[service] = index
			result.Services = append(result.Services, ComposeService{Name: service})
		}
		result.Services[index].Containers = append(result.Services[index].Containers, container)
	}
	slices.SortFunc(result.Services, func(a, b ComposeService) int {
		return strings.Compare(a.Name, b.Name)
	})
	return result
}

func composeColumnStarts(header string) []int {
	columns := strings.Fields(header)
	expected := []string{"NAME", "IMAGE", "COMMAND", "SERVICE", "CREATED", "STATUS", "PORTS"}
	if len(columns) == len(expected)+1 {
		expected = append(expected, "ENGINE")
	}
	if !slices.Equal(columns, expected) || strings.ContainsRune(header, '\t') {
		return nil
	}
	starts := make([]int, len(columns))
	end := 0
	for i, column := range columns {
		start := len(header) - len(strings.TrimLeft(header[end:], " "))
		if !strings.HasPrefix(header[start:], column) {
			return nil
		}
		starts[i] = start
		end = start + len(column)
	}
	return starts
}

func readComposeContainer(line string, starts []int) (ComposeContainer, string, bool) {
	// Compose's tabwriter aligns columns by rune count. Rows with an empty
	// final field may lose their trailing padding in terminal history.
	cells := []rune(line)
	fields := make([]string, len(starts))
	for i, start := range starts {
		if start >= len(cells) {
			break
		}
		if i > 0 && cells[start-1] != ' ' {
			return ComposeContainer{}, "", false
		}
		end := len(cells)
		if i+1 < len(starts) {
			end = min(end, starts[i+1])
		}
		fields[i] = strings.TrimSpace(string(cells[start:end]))
	}
	name, image, command, service, created, status, ports := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5], fields[6]
	for _, value := range []string{name, image, service} {
		if len(strings.Fields(value)) != 1 {
			return ComposeContainer{}, "", false
		}
	}
	// The default table quotes COMMAND. Checking it prevents a shifted or
	// malformed row from hiding the original output.
	if _, err := strconv.Unquote(command); err != nil || !strings.HasPrefix(command, `"`) || created == "" || status == "" {
		return ComposeContainer{}, "", false
	}
	return ComposeContainer{
		Name: name, Image: image, Status: status, Ports: ports,
		State: composeContainerState(status),
	}, service, true
}

func composeContainerState(status string) ComposeContainerState {
	status = strings.ToLower(status)
	if strings.HasPrefix(status, "restarting ") || status == "restarting" {
		return ComposeStatusRestarting
	}
	if strings.Contains(status, "(unhealthy)") || status == "unhealthy" {
		return ComposeStatusUnhealthy
	}
	if tail, ok := strings.CutPrefix(status, "exited ("); ok {
		if code, _, found := strings.Cut(tail, ")"); found {
			if n, err := strconv.Atoi(code); err == nil {
				if n == 0 {
					return ComposeStatusNormalExit
				}
				return ComposeStatusFailedExit
			}
		}
	}
	return ComposeStatusNormal
}
