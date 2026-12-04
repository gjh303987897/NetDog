package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

type Inspection string

const (
	Processes    Inspection = "processes"
	Listeners    Inspection = "listeners"
	inspectLimit            = 500
)

type Process struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	User   string `json:"user"`
	Memory int64  `json:"memory"`
}

type Listener struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	PID      int    `json:"pid"`
	Name     string `json:"name"`
}

type Inventory struct {
	Processes    []Process            `json:"processes"`
	Listeners    []Listener           `json:"listeners"`
	Entries      []InventoryEntry     `json:"entries"`
	TmuxSessions []TmuxSession        `json:"-"`
	Context      string               `json:"-"`
	Limited      bool                 `json:"limited"`
	At           time.Time            `json:"-"`
	Kubernetes   *KubernetesInventory `json:"-"`
}

// Inspect queries only the selected inventory on the collector's own target.
func (c *Collector) Inspect(ctx context.Context, kind Inspection) (Inventory, error) {
	if c.platform == "" {
		if err := c.detect(ctx); err != nil {
			return Inventory{}, err
		}
	}
	if IsKubernetes(kind) {
		return c.inspectKubernetes(ctx, kind)
	}
	if kind != Processes && kind != Listeners {
		return c.inspectResources(ctx, kind)
	}
	var result Inventory
	var out []byte
	var err error
	switch {
	case c.platform == "windows" && kind == Processes:
		out, err = c.exec(ctx, PowerShell(windowsProcesses))
	case c.platform == "windows" && kind == Listeners:
		out, err = c.exec(ctx, PowerShell(windowsListeners))
	case (c.platform == "linux" || c.platform == "darwin") && kind == Processes:
		out, err = c.exec(ctx, `export LC_ALL=C; ps -A -o pid= -o rss= -o user= -o comm=`)
	case c.platform == "linux" && kind == Listeners:
		out, err = c.exec(ctx, `export LC_ALL=C; ss -H -l -n -t -u -p`)
	case c.platform == "darwin" && kind == Listeners:
		out, err = c.exec(ctx, darwinListeners)
	default:
		return result, fmt.Errorf("inventory is unavailable on %s", c.platform)
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		return result, err
	}
	if len(out) > MaxOutput {
		return result, fmt.Errorf("system inventory exceeded output limit")
	}
	switch {
	case c.platform == "windows":
		if err := json.Unmarshal(out, &result); err != nil {
			return Inventory{}, fmt.Errorf("invalid system inventory response: %w", err)
		}
	case kind == Processes:
		result.Processes = parseProcesses(string(out))
	case c.platform == "linux":
		result.Listeners = parseSS(string(out))
	default:
		result.Listeners = parseLSOF(string(out))
	}
	if len(result.Processes) > inspectLimit {
		result.Processes, result.Limited = result.Processes[:inspectLimit], true
	}
	if len(result.Listeners) > inspectLimit {
		result.Listeners, result.Limited = result.Listeners[:inspectLimit], true
	}
	result.At = time.Now()
	return result, nil
}

func parseProcesses(out string) []Process {
	var rows []Process
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		rss, rssErr := strconv.ParseInt(fields[1], 10, 64)
		if err == nil && pid > 0 && rssErr == nil && rss >= 0 && rss <= (1<<63-1)/1024 {
			rows = append(rows, Process{PID: pid, User: fields[2], Name: strings.Join(fields[3:], " "), Memory: rss * 1024})
		}
	}
	return rows
}

func endpoint(value string) (string, int) {
	addr, port, err := net.SplitHostPort(value)
	if err != nil {
		idx := strings.LastIndexByte(value, ':')
		if idx < 0 {
			return "", 0
		}
		addr, port = value[:idx], value[idx+1:]
	}
	n, _ := strconv.Atoi(port)
	if n < 1 || n > 65535 {
		return "", 0
	}
	return addr, n
}

func parseSS(out string) []Listener {
	var rows []Listener
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) < 6 || (f[0] != "tcp" && f[0] != "udp") {
			continue
		}
		addr, port := endpoint(f[4])
		if port == 0 {
			continue
		}
		row := Listener{Protocol: f[0], Address: addr, Port: port}
		// One socket may be shared by several processes. Display the first
		// owner reported by ss, or an unknown owner when visibility is limited.
		if _, owner, ok := strings.Cut(line, `users:(("`); ok {
			row.Name, owner, _ = strings.Cut(owner, `",pid=`)
			pid, _, _ := strings.Cut(owner, ",")
			row.PID, _ = strconv.Atoi(pid)
		}
		rows = append(rows, row)
	}
	return rows
}

const darwinListeners = `export LC_ALL=C
lsof=/usr/sbin/lsof
[ -x "$lsof" ] || exit 127
printf 'TCP\n'
"$lsof" -nP -iTCP -sTCP:LISTEN -Fpcn 2>/dev/null
[ "$?" -le 1 ] || exit 1
printf 'UDP\n'
"$lsof" -nP -iUDP -Fpcn 2>/dev/null
[ "$?" -le 1 ]
`

func parseLSOF(out string) []Listener {
	var rows []Listener
	var owner Listener
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		switch {
		case line == "TCP" || line == "UDP":
			owner = Listener{Protocol: strings.ToLower(line)}
		case len(line) < 2:
		case line[0] == 'p':
			owner.PID, _ = strconv.Atoi(line[1:])
			owner.Name = ""
		case line[0] == 'c':
			owner.Name = line[1:]
		case line[0] == 'n' && !strings.Contains(line, "->"):
			addr, port := endpoint(line[1:])
			if port != 0 {
				row := owner
				row.Address, row.Port = addr, port
				rows = append(rows, row)
			}
		}
	}
	return rows
}

const inspectionEncoding = `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false);`

const windowsProcesses = inspectionEncoding + `
$rows=@(Get-Process | Select-Object -First 501 | ForEach-Object {
 @{pid=$_.Id;name=$_.ProcessName;memory=[long]$_.WorkingSet64}
}); @{processes=$rows} | ConvertTo-Json -Compress -Depth 4
`

const windowsListeners = inspectionEncoding + `
$names=@{}; Get-Process | ForEach-Object { $names[[int]$_.Id]=$_.ProcessName }
$rows=@(Get-NetTCPConnection | Where-Object State -eq Listen | Select-Object -First 501 | ForEach-Object {
 @{protocol='tcp';address=$_.LocalAddress;port=$_.LocalPort;pid=$_.OwningProcess;name=$names[[int]$_.OwningProcess]}
}); $rows+=@(Get-NetUDPEndpoint | Select-Object -First 501 | ForEach-Object {
 @{protocol='udp';address=$_.LocalAddress;port=$_.LocalPort;pid=$_.OwningProcess;name=$names[[int]$_.OwningProcess]}
}); @{listeners=$rows} | ConvertTo-Json -Compress -Depth 4
`
