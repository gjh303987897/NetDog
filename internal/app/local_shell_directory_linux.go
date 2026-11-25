//go:build linux && !android

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// MyGo owns the local PTY process. Match only direct child processes using the
// session marker already passed to each local shell, then read its cwd.
func localShellDirectory(id string) string {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return ""
	}
	marker := []byte("NETDOG_SESSION=" + id)
	for _, task := range tasks {
		children, err := os.ReadFile(filepath.Join("/proc/self/task", task.Name(), "children"))
		if err != nil {
			continue
		}
		for _, pid := range strings.Fields(string(children)) {
			proc := filepath.Join("/proc", pid)
			environ, err := os.ReadFile(filepath.Join(proc, "environ"))
			if err != nil {
				continue
			}
			for entry := range bytes.SplitSeq(environ, []byte{0}) {
				if bytes.Equal(entry, marker) {
					if dir, err := os.Readlink(filepath.Join(proc, "cwd")); err == nil && filepath.IsAbs(dir) {
						return dir
					}
					break
				}
			}
		}
	}
	return ""
}
