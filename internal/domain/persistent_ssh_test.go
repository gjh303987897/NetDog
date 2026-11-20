package domain

import "testing"

func TestPersistentSessionStatus(t *testing.T) {
	failed := PersistentTaskStatus{State: TaskFailed, Signal: "TERM"}
	running := PersistentTaskStatus{State: TaskRunning}
	idle := PersistentTaskStatus{State: TaskUnknown}
	if got := PersistentSessionStatus([]PersistentTaskStatus{idle, failed, running}); got != running {
		t.Fatalf("running pane was hidden by another pane: %+v", got)
	}
	if got := PersistentSessionStatus([]PersistentTaskStatus{idle, failed}); got != failed {
		t.Fatalf("known task failure was hidden by an untracked pane: %+v", got)
	}
	if got := PersistentSessionStatus(nil); got.State != TaskMissing {
		t.Fatalf("no panes: %+v", got)
	}
}
