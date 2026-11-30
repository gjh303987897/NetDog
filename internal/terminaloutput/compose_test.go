package terminaloutput

import (
	"fmt"
	"strings"
	"testing"
	"text/tabwriter"
)

const composeHeader = "NAME\tIMAGE\tCOMMAND\tSERVICE\tCREATED\tSTATUS\tPORTS"

func composeTable(lines ...string) string {
	var table strings.Builder
	writer := tabwriter.NewWriter(&table, 0, 0, 3, ' ', 0)
	for _, line := range lines {
		fmt.Fprintln(writer, line)
	}
	_ = writer.Flush()
	return table.String()
}

func TestInspectComposePS(t *testing.T) {
	const ports = "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp"
	rows := []string{
		`demo-web-2	nginx	"nginx -g \"daemon …"	web	2 hours ago	Up 2 hours (unhealthy)	` + ports,
		`demo-db-1	postgres	"postgres -c name=测试"	db	2 hours ago	Restarting (1) 2 seconds ago	`,
		`demo-web-1	nginx	"nginx -g daemon"	web	2 hours ago	Exited (137) 1 minute ago	`,
		`demo-init	alpine	"sh -c 'exit 0'"	init	2 hours ago	Exited (0) 2 hours ago	`,
	}
	for _, flag := range []string{"-a", "--all"} {
		for _, withEngine := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/engine=%v", flag, withEngine), func(t *testing.T) {
				lines := append([]string{composeHeader}, rows...)
				if withEngine {
					lines[0] += "\tENGINE"
					for i := 1; i < len(lines); i++ {
						lines[i] += "\tlocal"
					}
				}
				command := "docker compose ps " + flag
				table := composeTable(lines...)
				// The desktop terminal may drop padding for blank final cells.
				tableLines := strings.Split(table, "\n")
				for i := range tableLines {
					tableLines[i] = strings.TrimRight(tableLines[i], " ")
				}
				history := "dev$ " + command + "\r\n" + strings.Join(tableLines, "\r\n")
				if InspectLens(history) != nil {
					t.Fatal("formatted output appeared before the prompt returned")
				}
				lens := InspectLens(history + "dev$ ")
				if lens == nil || lens.Title != command || lens.Compose == nil {
					t.Fatalf("missing Compose Lens: %+v", lens)
				}
				result := lens.Compose
				if result.Total != 4 || len(result.Services) != 3 ||
					result.Services[0].Name != "db" || result.Services[1].Name != "init" || result.Services[2].Name != "web" {
					t.Fatalf("wrong total or service grouping: %+v", result)
				}
				db, init := result.Services[0].Containers[0], result.Services[1].Containers[0]
				web := result.Services[2].Containers
				if db.State != ComposeStatusRestarting || db.Ports != "" ||
					init.State != ComposeStatusNormalExit || init.Status != "Exited (0) 2 hours ago" ||
					len(web) != 2 || web[0].Name != "demo-web-2" || web[0].Image != "nginx" ||
					web[0].Ports != ports || web[0].State != ComposeStatusUnhealthy ||
					web[1].Name != "demo-web-1" || web[1].State != ComposeStatusFailedExit {
					t.Fatalf("wrong container fields, statuses or order: %+v", result)
				}
			})
		}
	}
}

func TestComposePSEmptyAndContainerLimit(t *testing.T) {
	if lens := InspectLens("dev$ docker compose ps -a\n" + composeTable(composeHeader) + "dev$ "); lens == nil ||
		lens.Compose == nil || lens.Compose.Total != 0 || len(lens.Compose.Services) != 0 {
		t.Fatalf("missing empty result: %+v", lens)
	}
	lines := []string{composeHeader}
	for i := range maxContainers + 1 {
		lines = append(lines, fmt.Sprintf("demo-web-%03d\tnginx\t\"nginx\"\tweb\t2 minutes ago\tUp 2 minutes\t80/tcp", i))
	}
	lens := InspectLens("dev$ docker compose ps -a\n" + composeTable(lines...) + "dev$ ")
	if lens == nil || lens.Compose == nil || lens.Compose.Total != maxContainers+1 ||
		len(lens.Compose.Services) != 1 || len(lens.Compose.Services[0].Containers) != maxContainers ||
		lens.Compose.Services[0].Containers[maxContainers-1].Name != "demo-web-099" {
		t.Fatalf("container limit or total is wrong: %+v", lens)
	}
}

func TestComposePSLeavesUnexpectedOutputRaw(t *testing.T) {
	const command = "docker compose ps -a"
	const row = `demo-web-1	nginx	"nginx -g daemon"	web	2 hours ago	Up 2 hours	80/tcp`
	table := composeTable(composeHeader, row)
	for _, tc := range []struct{ name, command, output string }{
		{"daemon error", command, "Cannot connect to the Docker daemon\n"},
		{"trailing error", command, table + "Error response from daemon: context canceled\n"},
		{"prefixed diagnostic", command, "WARN[0000] invalid Compose configuration\n" + table},
		{"unexpected columns", command, composeTable(composeHeader + "\tSIZE")},
		{"broken row", command, composeTable(composeHeader, strings.Replace(row, `"nginx -g daemon"`, "broken", 1))},
		{"json response", command, `{"Service":"web"}` + "\n"},
		{"extra option", command + " --format json", table},
		{"service filter", command + " web", table},
		{"pipeline", command + " | cat", table},
		{"without all flag", "docker compose ps", table},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := InspectLens("dev$ " + tc.command + "\n" + tc.output + "dev$ "); got != nil {
				t.Fatalf("unexpected output hid raw terminal: %+v", got)
			}
		})
	}
}
