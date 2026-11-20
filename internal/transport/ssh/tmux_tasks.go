package ssh

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"netcatty/internal/domain"
)

const tmuxPaneStatusFormat = "netdog|#{pane_id}|#{pane_dead}|#{pane_dead_status}|#{pane_dead_signal}|#{pane_command_running}|#{pane_command_end_time}|#{pane_command_status}"

func validTmuxPane(pane string) bool {
	number, ok := strings.CutPrefix(pane, "%")
	if !ok || number == "" {
		return false
	}
	for _, r := range number {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// StartTmuxTask starts a command in an otherwise empty pane. Set remain-on-exit
// before starting the command so even a process that exits immediately leaves a result.
func StartTmuxTask(ctx context.Context, route []domain.Host, knownHosts string, verify bool, approve HostKeyApprover, name, command string) (string, error) {
	if !ValidTmuxSessionName(name) || strings.TrimSpace(command) == "" || len(command) > 8192 ||
		strings.ContainsAny(command, "\x00") {
		return "", errors.New("invalid persistent task")
	}
	target := "=" + name
	// The argument to sh starts with a fixed prefix and ends with a shell
	// quote, so tmux cannot interpret any part of the command as its separator.
	script := "exec sh -c " + shQuote(command)
	line := "tmux new-session -d -P -F '#{pane_id}' -s " + name + " ''" +
		` \; set-option -t ` + target + ": destroy-unattached off" +
		` \; set-option -w -t ` + target + ": remain-on-exit on" +
		` \; respawn-pane -k -t ` + target + ": -- sh -c " + shQuote(script)
	out, _, err := runTmuxTaskCommand(ctx, route, knownHosts, verify, approve, line)
	if err != nil {
		return "", err
	}
	for _, pane := range strings.Fields(out) {
		if validTmuxPane(pane) {
			return pane, nil
		}
	}
	return "", errors.New("tmux did not return a task pane")
}

// ReadTmuxStatus uses the saved SSH route and queries only the named session.
func ReadTmuxStatus(ctx context.Context, route []domain.Host, knownHosts string, verify bool, record domain.PersistentSSHSession) (domain.PersistentTaskStatus, error) {
	unknown := domain.PersistentTaskStatus{State: domain.TaskUnknown}
	if !ValidTmuxSessionName(record.Name) {
		return unknown, errors.New("invalid tmux session name")
	}
	out, stderr, err := runTmuxTaskCommand(ctx, route, knownHosts, verify, nil,
		"tmux list-panes -s -t ="+record.Name+" -F "+shQuote(tmuxPaneStatusFormat))
	if err != nil {
		if tmuxSessionMissing(err, stderr, record.Name) {
			return domain.PersistentTaskStatus{State: domain.TaskMissing}, nil
		}
		return unknown, err
	}
	return parseTmuxStatus(out, record.Pane)
}

// ListPersistentTmuxSessions discovers older app sessions left on a selected host.
func ListPersistentTmuxSessions(ctx context.Context, route []domain.Host, knownHosts string, verify bool, approve HostKeyApprover) ([]string, error) {
	out, stderr, err := runTmuxTaskCommand(ctx, route, knownHosts, verify, approve, "tmux list-sessions -F '#{session_name}'")
	if err != nil {
		if tmuxSessionMissing(err, stderr, "") {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for line := range strings.SplitSeq(out, "\n") {
		if name := strings.TrimSpace(line); ValidTmuxSessionName(name) {
			names = append(names, name)
		}
	}
	return names, nil
}

func runTmuxTaskCommand(ctx context.Context, route []domain.Host, knownHosts string, verify bool, approve HostKeyApprover, command string) (string, string, error) {
	client, err := DialClientRouteWithApproval(ctx, route, knownHosts, verify, approve)
	if err != nil {
		return "", "", err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()
	session, err := client.NewSession()
	if err != nil {
		return "", "", err
	}
	defer session.Close()
	var stdout, stderr tmuxDiagnostic
	session.Stdout, session.Stderr = &stdout, &stderr
	err = session.Run(command)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return string(stdout), string(stderr), err
}

func parseTmuxStatus(output, taskPane string) (domain.PersistentTaskStatus, error) {
	var panes []domain.PersistentTaskStatus
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "|")
		if len(fields) != 8 || fields[0] != "netdog" || !validTmuxPane(fields[1]) {
			continue
		}
		if taskPane != "" && taskPane != fields[1] {
			continue
		}
		status := tmuxPaneStatus(fields, taskPane != "")
		if taskPane != "" {
			return status, nil
		}
		panes = append(panes, status)
	}
	if len(panes) > 0 {
		return domain.PersistentSessionStatus(panes), nil
	}
	return domain.PersistentTaskStatus{State: domain.TaskUnknown}, fmt.Errorf("tmux pane status is unavailable")
}

func tmuxPaneStatus(fields []string, dedicated bool) domain.PersistentTaskStatus {
	exitStatus := func(raw string) domain.PersistentTaskStatus {
		code, err := strconv.Atoi(raw)
		if err != nil {
			return domain.PersistentTaskStatus{State: domain.TaskUnknown}
		}
		if code == 0 {
			return domain.PersistentTaskStatus{State: domain.TaskCompleted, ExitCode: &code}
		}
		return domain.PersistentTaskStatus{State: domain.TaskFailed, ExitCode: &code}
	}
	if fields[2] == "1" {
		if fields[4] != "" && fields[4] != "0" {
			return domain.PersistentTaskStatus{State: domain.TaskFailed, Signal: fields[4]}
		}
		return exitStatus(fields[3])
	}
	if fields[2] != "0" {
		return domain.PersistentTaskStatus{State: domain.TaskUnknown}
	}
	if dedicated || fields[5] == "1" {
		return domain.PersistentTaskStatus{State: domain.TaskRunning}
	}
	if end, err := strconv.ParseInt(fields[6], 10, 64); err == nil && end > 0 {
		return exitStatus(fields[7])
	}
	// A zero command flag can also mean the shell has never sent OSC 133.
	return domain.PersistentTaskStatus{State: domain.TaskUnknown}
}
