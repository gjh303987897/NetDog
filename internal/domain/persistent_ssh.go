package domain

// PersistentSSHSession identifies a remote session independently of its local tab.
// RouteKey binds it to the original SSH endpoint and account without saving credentials.
type PersistentSSHSession struct {
	Name     string `json:"name"`
	HostID   string `json:"hostId"`
	RouteKey string `json:"routeKey"`
	Pane     string `json:"pane,omitempty"` // Set for commands started from the task launcher.
}

type PersistentTaskState string

const (
	TaskUnknown   PersistentTaskState = "unknown"
	TaskRunning   PersistentTaskState = "running"
	TaskFailed    PersistentTaskState = "failed"
	TaskCompleted PersistentTaskState = "completed"
	TaskMissing   PersistentTaskState = "missing"
)

type PersistentTaskStatus struct {
	State    PersistentTaskState
	ExitCode *int
	Signal   string
}

// PersistentSessionStatus summarizes panes when monitoring an interactive session.
// A live task takes precedence, followed by a known failure or an unknown pane.
func PersistentSessionStatus(panes []PersistentTaskStatus) PersistentTaskStatus {
	priority := map[PersistentTaskState]int{
		TaskRunning: 4, TaskFailed: 3, TaskUnknown: 2, TaskCompleted: 1,
	}
	result := PersistentTaskStatus{State: TaskMissing}
	for _, pane := range panes {
		if priority[pane.State] > priority[result.State] {
			result = pane
		}
	}
	return result
}
