package ssh

import (
	"testing"

	"netcatty/internal/domain"
)

func TestTmuxTaskStatusUsesExitStatusAndTrackedPane(t *testing.T) {
	for _, tc := range []struct {
		label  string
		output string
		pane   string
		state  domain.PersistentTaskState
		code   int
	}{
		{"tracked running", "netdog|%4|0|||||\nnetdog|%5|1|0||||", "%4", domain.TaskRunning, -1},
		{"tracked completed", "netdog|%4|1|0||||\nnetdog|%5|0|||||", "%4", domain.TaskCompleted, 0},
		{"tracked failed", "netdog|%4|1|19||||", "%4", domain.TaskFailed, 19},
		{"tracked killed", "netdog|%4|1||TERM|||", "%4", domain.TaskFailed, -1},
		{"interactive running", "netdog|%4|0|||1|100|0", "", domain.TaskRunning, -1},
		{"interactive completed", "netdog|%4|0|||0|100|0", "", domain.TaskCompleted, 0},
		{"unsupported interactive shell", "netdog|%4|0|||||", "", domain.TaskUnknown, -1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got, err := parseTmuxStatus(tc.output, tc.pane)
			if err != nil || got.State != tc.state {
				t.Fatalf("status = %+v, error = %v; want %s", got, err, tc.state)
			}
			if tc.code >= 0 && (got.ExitCode == nil || *got.ExitCode != tc.code) {
				t.Fatalf("status = %+v; want exit code %d", got, tc.code)
			}
		})
	}
}
