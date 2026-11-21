package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	Services              Inspection = "services"
	Tmux                  Inspection = "tmux"
	DockerContainers      Inspection = "docker-containers"
	DockerImages          Inspection = "docker-images"
	KubernetesPods        Inspection = "kubernetes-pods"
	KubernetesDeployments Inspection = "kubernetes-deployments"
	KubernetesServices    Inspection = "kubernetes-services"
	KubernetesNodes       Inspection = "kubernetes-nodes"
)

var ErrInspectionUnsupported = errors.New("inspection unsupported on target")

type MissingToolError struct{ Tool string }

func (e *MissingToolError) Error() string { return e.Tool + " is unavailable" }

type InventoryEntry struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type TmuxSession struct {
	Name    string
	Windows int
	Clients int
}

func (c *Collector) inspectResources(ctx context.Context, kind Inspection) (Inventory, error) {
	tool, command := resourceCommand(c.platform, kind)
	if command == "" {
		return Inventory{}, ErrInspectionUnsupported
	}
	out, err := c.exec(ctx, command)
	if ctx.Err() != nil {
		return Inventory{}, ctx.Err()
	}
	if len(out) > MaxOutput {
		return Inventory{}, errors.New("system inventory exceeded output limit")
	}
	var result Inventory
	if err != nil {
		diagnostic := strings.TrimSpace(string(out))
		if kind == Tmux && noTmuxSessions(diagnostic) {
			return Inventory{At: time.Now()}, nil
		}
		if tool != "" && commandNotFound(err) {
			return Inventory{}, &MissingToolError{Tool: tool}
		}
		if diagnostic != "" {
			runes := []rune(diagnostic)
			return Inventory{}, fmt.Errorf("%w: %s", err, string(runes[:min(600, len(runes))]))
		}
		return Inventory{}, err
	}
	text := string(out)
	switch kind {
	case Services:
		switch c.platform {
		case "linux":
			result.Entries = parseSystemdServices(text)
		case "darwin":
			result.Entries = parseLaunchdServices(text)
		case "windows":
			err = json.Unmarshal(out, &result)
		}
	case Tmux:
		result.TmuxSessions = parseTmuxSessions(text)
	case DockerContainers, DockerImages:
		result.Entries, err = parseDockerEntries(text, kind)
	default:
		result.Context, result.Entries, err = parseKubernetesEntries(text, kind)
	}
	if err != nil {
		return Inventory{}, fmt.Errorf("invalid system inventory response: %w", err)
	}
	if len(result.Entries) > inspectLimit {
		result.Entries, result.Limited = result.Entries[:inspectLimit], true
	}
	if len(result.TmuxSessions) > inspectLimit {
		result.TmuxSessions, result.Limited = result.TmuxSessions[:inspectLimit], true
	}
	result.At = time.Now()
	return result, nil
}

func resourceCommand(platform string, kind Inspection) (tool, command string) {
	if platform != "linux" && platform != "darwin" && platform != "windows" {
		return "", ""
	}
	switch kind {
	case Services:
		switch platform {
		case "linux":
			return "systemctl", unixTool("systemctl",
				"SYSTEMD_COLORS=0 systemctl list-units --type=service --all --no-pager --no-legend --plain --full")
		case "darwin":
			return "launchctl", unixTool("launchctl", "launchctl list")
		case "windows":
			return "", PowerShell(windowsServices)
		}
	case Tmux:
		if platform != "windows" {
			return "tmux", unixTool("tmux", "tmux list-sessions -F '#{session_windows}\t#{session_attached}\t#{session_name}'")
		}
	case DockerContainers, DockerImages:
		args := "container ls --all"
		if kind == DockerImages {
			args = "image ls"
		}
		// The json template works with clients older than the "json" alias.
		output := args + " --format '{{json .}}'"
		if platform == "windows" {
			return "docker", PowerShell(windowsTool("docker", "& $tool "+output+"\nexit $LASTEXITCODE"))
		}
		return "docker", unixTool("docker", "docker "+output)
	case KubernetesPods, KubernetesDeployments, KubernetesServices, KubernetesNodes:
		resource := map[Inspection]string{
			KubernetesPods: "pods", KubernetesDeployments: "deployments",
			KubernetesServices: "services", KubernetesNodes: "nodes",
		}[kind]
		// Never fetch raw resource specs. The standard table includes useful
		// statuses such as CrashLoopBackOff that aren't in a Pod's phase alone.
		args := "get " + resource + " --request-timeout=8s --no-headers"
		if platform == "windows" {
			return "kubectl", PowerShell(windowsTool("kubectl", `
$context = & $tool config current-context
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
[Console]::WriteLine($context)
& $tool `+args+`
exit $LASTEXITCODE`))
		}
		return "kubectl", unixTool("kubectl", `
context=$(kubectl config current-context) || exit $?
printf '%s\n' "$context"
kubectl `+args)
	}
	return "", ""
}

// These arguments are fixed by resourceCommand. Inventory values and user
// filters are display data and never become arguments to an executable.
func unixTool(tool, script string) string {
	return "export LC_ALL=C\ncommand -v " + tool + " >/dev/null 2>&1 || exit 127\n" + script
}

func windowsTool(tool, script string) string {
	return inspectionEncoding + `
$tool = (Get-Command ` + tool + `.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
if (-not $tool) { exit 127 }
` + script
}

func commandNotFound(err error) bool {
	// Local exec uses ExitCode, and x/crypto/ssh uses ExitStatus.
	var local interface{ ExitCode() int }
	var remote interface{ ExitStatus() int }
	return (errors.As(err, &local) && local.ExitCode() == 127) ||
		(errors.As(err, &remote) && remote.ExitStatus() == 127)
}

const windowsServices = inspectionEncoding + `
$rows=@(Get-Service | Select-Object -First 501 | ForEach-Object {
 @{name=$_.Name;status=$_.Status.ToString();detail=$_.DisplayName}
}); @{entries=$rows} | ConvertTo-Json -Compress -Depth 4
`

func parseSystemdServices(out string) []InventoryEntry {
	var rows []InventoryEntry
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) >= 4 && strings.HasSuffix(fields[0], ".service") {
			status := fields[2] + " / " + fields[3]
			if fields[1] != "loaded" {
				status = fields[1] + " / " + status
			}
			rows = append(rows, InventoryEntry{fields[0], status, strings.Join(fields[4:], " ")})
		}
	}
	return rows
}

func parseLaunchdServices(out string) []InventoryEntry {
	var rows []InventoryEntry
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		exit, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		// PID "-" means there is no process now. Status is the last exit
		// code (or a negative signal), so it is not a live process state.
		row := InventoryEntry{Name: fields[2], Status: strconv.Itoa(exit)}
		if pid, err := strconv.Atoi(fields[0]); err == nil && pid > 0 {
			row.Detail = fmt.Sprintf("PID %d", pid)
		}
		rows = append(rows, row)
	}
	return rows
}

func noTmuxSessions(diagnostic string) bool {
	return diagnostic == "no sessions" || strings.HasPrefix(diagnostic, "no server running on ") ||
		(strings.HasPrefix(diagnostic, "error connecting to ") && strings.HasSuffix(diagnostic, " (No such file or directory)"))
}

func parseTmuxSessions(out string) []TmuxSession {
	var rows []TmuxSession
	for line := range strings.Lines(out) {
		fields := strings.SplitN(strings.TrimRight(line, "\r\n"), "\t", 3)
		if len(fields) == 3 && fields[2] != "" {
			windows, windowsErr := strconv.Atoi(fields[0])
			clients, clientsErr := strconv.Atoi(fields[1])
			if windowsErr == nil && clientsErr == nil {
				rows = append(rows, TmuxSession{fields[2], windows, clients})
			}
		}
	}
	return rows
}

func parseDockerEntries(out string, kind Inspection) ([]InventoryEntry, error) {
	var rows []InventoryEntry
	for line := range strings.Lines(out) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var item struct {
			ID, Names, Image, Status, Ports, Repository, Tag, Size string
		}
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, err
		}
		if item.ID == "" {
			return nil, errors.New("missing Docker object ID")
		}
		if kind == DockerImages {
			rows = append(rows, InventoryEntry{item.Repository + ":" + item.Tag, item.Size, item.ID})
			continue
		}
		detail := item.Image + " · " + item.ID
		if item.Ports != "" {
			detail += " · " + item.Ports
		}
		rows = append(rows, InventoryEntry{item.Names, item.Status, detail})
	}
	return rows, nil
}

func parseKubernetesEntries(out string, kind Inspection) (string, []InventoryEntry, error) {
	contextName, body, _ := strings.Cut(out, "\n")
	if contextName = strings.TrimSpace(contextName); contextName == "" {
		return "", nil, errors.New("missing Kubernetes context")
	}
	var rows []InventoryEntry
	for line := range strings.Lines(body) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// Read only the leading columns in the standard tables for these
		// built-in resource types.
		switch kind {
		case KubernetesPods:
			if len(fields) >= 5 {
				rows = append(rows, InventoryEntry{fields[0], fields[2], fields[1]})
			}
		case KubernetesDeployments:
			if len(fields) >= 5 {
				rows = append(rows, InventoryEntry{fields[0], "", fields[1]})
			}
		case KubernetesServices:
			if len(fields) >= 6 {
				rows = append(rows, InventoryEntry{fields[0], fields[1], fields[2] + " · " + fields[4]})
			}
		case KubernetesNodes:
			if len(fields) >= 5 {
				rows = append(rows, InventoryEntry{fields[0], fields[1], fields[2] + " · " + fields[4]})
			}
		}
	}
	return contextName, rows, nil
}
