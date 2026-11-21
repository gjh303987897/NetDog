package plugins

import (
	"fmt"
	"strings"
	"testing"

	"netcatty/internal/plugins/builtin"
)

func TestTerminalLensesExecuteEmbeddedWASM(t *testing.T) {
	m, err := OpenWithDefaults(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()

	dockerTable := fmt.Sprintf("%-18s%-12s%-16s%-14s%-15s%-27s%s\n",
		"CONTAINER ID", "IMAGE", "COMMAND", "CREATED", "STATUS", "PORTS", "NAMES") +
		fmt.Sprintf("%-18s%-12s%-16s%-14s%-15s%-27s%s\n",
			"19f267bb399d", "nginx:test", `"serve web"`, "5 minutes ago", "Up 5 minutes", "0.0.0.0:8080->80/tcp", "edge") +
		fmt.Sprintf("%-18s%-12s%-16s%-14s%-15s%-27s%s\n",
			"981ae8a8ee12", "alpine", `"sleep 5"`, "1 minute ago", "Exited (0)", "", "batch")
	for _, test := range []struct {
		id, command, output string
		want                []string
	}{
		{builtin.GitStatusID, "git status", "On branch main\nChanges to be committed:\n  (use git restore)\n\tnew file: stage.go\n\nChanges not staged for commit:\n\tmodified: edit.go\n\nUntracked files:\n\tnew notes.txt\n",
			[]string{"On branch main", "已暂存 (1)", "未暂存 (1)", "未跟踪 (1)", "new notes.txt"}},
		{builtin.GitStatusID, "git status -sb", "## main...origin/main\nMM app.go\nUU conflict.go\n?? new.txt\n",
			[]string{"main...origin/main", "已暂存 (1)", "未暂存 (1)", "未跟踪 (1)", "冲突 (1)", "conflict.go"}},
		{builtin.GitStatusID, "git status", "位于分支 main\n无文件要提交，工作区干净\n", []string{"没有列出的改动。"}},
		{builtin.GitStatusID, "git status --porcelain", "", []string{"没有列出的改动。"}},
		{builtin.GitStatusID, "git status", "fatal: not a git repository\n", nil},
		{builtin.GitStatusID, "git status | cat", "On branch main\nnothing to commit, working tree clean\n", nil},
		{builtin.DockerPSID, "docker ps -a", dockerTable,
			[]string{"容器数：2", "edge · Up 5 minutes", "nginx:test", "端口：0.0.0.0:8080-\\u003e80/tcp", "batch · Exited (0)"}},
		{builtin.DockerPSID, "docker ps", strings.SplitAfterN(dockerTable, "\n", 2)[0], []string{"没有列出的容器。"}},
		{builtin.DockerPSID, "docker ps", "Cannot connect to the Docker daemon\n", nil},
		{builtin.DockerPSID, "docker ps -q", "19f267bb399d\n", nil},
	} {
		snapshot := "dev$ " + test.command + "\x1b[0m\r\n" + strings.ReplaceAll(test.output, "\n", "\x1b[0m\r\n") + "dev$ \x1b[0m\r\n"
		for i := range 3 {
			text := snapshot
			switch i {
			case 1:
				text = strings.TrimSuffix(snapshot, "dev$ \x1b[0m\r\n")
			case 2:
				text = snapshot + "dev$ echo next\r\nnext\r\ndev$ \r\n"
			}
			raw, err := m.Call(test.id, "terminal.snapshot", map[string]any{"text": text, "locale": "zh-Hans"}, maxCallDuration)
			if err != nil {
				t.Fatalf("%s: %v", test.command, err)
			}
			if i != 0 || len(test.want) == 0 {
				if string(raw) != "null" {
					t.Fatalf("%s case %d: expected raw terminal, got %s", test.command, i, raw)
				}
				continue
			}
			for _, want := range test.want {
				if !strings.Contains(string(raw), want) {
					t.Fatalf("%s: missing %q in %s", test.command, want, raw)
				}
			}
		}
	}
}
