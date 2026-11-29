package terminaloutput

import (
	"fmt"
	"strings"
	"testing"
)

func TestInspectLens(t *testing.T) {
	format := "%-15s%-11s%-12s%-12s%-14s%-12s%s\r\n"
	header := fmt.Sprintf(format, "CONTAINER ID", "IMAGE", "COMMAND", "CREATED", "STATUS", "PORTS", "NAMES")
	row := fmt.Sprintf(format, "0123456789ab", "alpine", `"sh"`, "1 hour ago", "Up 1 hour", "80/tcp", "demo")
	for _, test := range []struct{ command, output, label, detail string }{
		{"git status", "On branch main\r\nChanges not staged for commit:\r\n\tmodified:   demo.go\r\n", "未暂存 (1)", "demo.go"},
		{"git status -sb", "## main\r\n?? sample.go\r\n", "未跟踪 (1)", "sample.go"},
		{"docker ps", header + row, "容器数：1", "端口：80/tcp"},
		{"docker ps --all", header, "没有列出的容器。", ""},
	} {
		t.Run(test.command, func(t *testing.T) {
			snapshot := "host$ " + test.command + "\r\n" + test.output
			if got := InspectLens(snapshot); got != nil {
				t.Fatalf("result appeared before the prompt: %#v", got)
			}
			got := InspectLens(snapshot + "host$ ")
			if got == nil || got.Token == "" {
				t.Fatal("missing completed summary")
			}
			var lines []string
			for _, row := range got.Rows {
				lines = append(lines, row.Text("zh-Hans"))
			}
			text := strings.Join(lines, "\n")
			if !strings.Contains(text, test.label) || !strings.Contains(text, test.detail) {
				t.Fatalf("unexpected result: %q", text)
			}
		})
	}
	for _, command := range []string{"git log", "git status --porcelain=v2", "docker run", "docker ps --format=json", "echo git status"} {
		if got := InspectLens("host$ " + command + "\r\n" + header + "host$ "); got != nil {
			t.Fatalf("unsupported command produced a summary: %q", command)
		}
	}
}
