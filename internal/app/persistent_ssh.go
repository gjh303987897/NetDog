package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

const persistentSSHInterval = 10 * time.Second

type persistentSSHWorkspace struct {
	query    string
	records  []domain.PersistentSSHSession
	status   map[string]domain.PersistentTaskStatus
	poll     *persistentSSHPoll
	nextPoll time.Time
	draft    *persistentTaskDraft
	scan     *persistentSSHPoll
	feedback i18n.Message
}

type persistentSSHPoll struct{ cancel context.CancelFunc }

type persistentTaskDraft struct {
	host    domain.Host
	command string
	cancel  context.CancelFunc
	failed  string
}

func persistentRouteKey(route []domain.Host) string {
	hash := sha256.New()
	for _, hop := range route {
		fmt.Fprintf(hash, "%q:%d:%q\n", hop.Hostname, hop.Port, hop.Username)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (a *App) findPersistentSSH(name string) (domain.PersistentSSHSession, bool) {
	for _, record := range a.persistentSSH.records {
		if record.Name == name {
			return record, true
		}
	}
	return domain.PersistentSSHSession{}, false
}

func (a *App) rememberPersistentSSH(name string, route []domain.Host, pane string) {
	if a.addPersistentSSHRecord(name, route, pane) {
		_ = a.persist()
	}
}

func (a *App) addPersistentSSHRecord(name string, route []domain.Host, pane string) bool {
	if _, found := a.findPersistentSSH(name); found || len(route) == 0 {
		return false
	}
	a.persistentSSH.records = append(a.persistentSSH.records, domain.PersistentSSHSession{
		Name: name, HostID: route[len(route)-1].ID, RouteKey: persistentRouteKey(route), Pane: pane,
	})
	a.persistentSSH.nextPoll = time.Time{}
	return true
}

func (a *App) restorePersistentSSHRecords(tabs []domain.Session) {
	for _, tab := range tabs {
		if !sshTransport.ValidTmuxSessionName(tab.SSHSessionName) {
			continue
		}
		if host, ok := a.hostForSession(tab); ok && host.Protocol == domain.ProtocolSSH {
			if route, err := a.sshRoute(host); err == nil {
				a.addPersistentSSHRecord(tab.SSHSessionName, route, "")
			}
		}
	}
}

func (a *App) forgetPersistentSSH(name string) {
	a.persistentSSH.records = slices.DeleteFunc(a.persistentSSH.records, func(record domain.PersistentSSHSession) bool {
		return record.Name == name
	})
	delete(a.persistentSSH.status, name)
}

func (a *App) persistentSSHHost(record domain.PersistentSSHSession) (domain.Host, []domain.Host) {
	for _, host := range a.Hosts {
		if host.ID == record.HostID && host.Protocol == domain.ProtocolSSH {
			route, err := a.sshRoute(host)
			if err == nil && persistentRouteKey(route) == record.RouteKey {
				return host, route
			}
		}
	}
	return domain.Host{}, nil
}

func (a *App) reconcilePersistentSSH() {
	workspace := &a.persistentSSH
	if a.Section != SectionPersistentSSH {
		if workspace.poll != nil {
			workspace.poll.cancel()
			workspace.poll = nil
		}
		workspace.nextPoll = time.Time{}
		return
	}
	if len(workspace.records) == 0 || workspace.poll != nil || time.Now().Before(workspace.nextPoll) {
		return
	}
	type check struct {
		record domain.PersistentSSHSession
		route  []domain.Host
	}
	var checks []check
	if workspace.status == nil {
		workspace.status = make(map[string]domain.PersistentTaskStatus)
	}
	for _, record := range workspace.records {
		_, route := a.persistentSSHHost(record)
		if route == nil {
			workspace.status[record.Name] = domain.PersistentTaskStatus{State: domain.TaskUnknown}
			continue
		}
		checks = append(checks, check{record, route})
	}
	if len(checks) == 0 {
		workspace.nextPoll = time.Now().Add(persistentSSHInterval)
		return
	}
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	ctx, cancel := context.WithCancel(context.Background())
	poll := &persistentSSHPoll{cancel: cancel}
	workspace.poll = poll
	go func() {
		defer cancel()
		for _, check := range checks {
			if ctx.Err() != nil {
				return
			}
			call, finish := context.WithTimeout(ctx, 5*time.Second)
			status, _ := sshTransport.ReadTmuxStatus(call, check.route, knownHosts, verify, check.record)
			finish()
			a.update(func() {
				current, found := a.findPersistentSSH(check.record.Name)
				if workspace.poll == poll && found && current == check.record {
					workspace.status[check.record.Name] = status
				}
			})
		}
		a.update(func() {
			if workspace.poll == poll {
				workspace.poll = nil
				workspace.nextPoll = time.Now().Add(persistentSSHInterval)
			}
		})
	}()
}

func (a *App) beginPersistentTask(host domain.Host) {
	if a.persistentSSH.draft == nil {
		a.persistentSSH.draft = &persistentTaskDraft{host: host}
	}
}

func (a *App) findRemotePersistentSSH(host domain.Host) {
	workspace := &a.persistentSSH
	if workspace.scan != nil {
		return
	}
	a.Section = SectionPersistentSSH
	route, err := a.sshRoute(host)
	if err != nil {
		workspace.feedback = i18n.M("The saved SSH route has changed.")
		return
	}
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	scan := &persistentSSHPoll{cancel: cancel}
	workspace.scan = scan
	workspace.feedback = i18n.M("Finding persistent sessions on %s…", host.Label)
	go func() {
		defer cancel()
		names, err := sshTransport.ListPersistentTmuxSessions(ctx, route, knownHosts, verify, a.approveHostKey)
		a.update(func() {
			if workspace.scan != scan {
				return
			}
			workspace.scan = nil
			if err != nil {
				workspace.feedback = i18n.M("Could not list persistent sessions on %s.", host.Label)
				return
			}
			workspace.feedback = i18n.M("Found %d persistent sessions on %s.", len(names), host.Label)
			for _, name := range names {
				a.addPersistentSSHRecord(name, route, "")
			}
			_ = a.persist()
		})
	}()
}

func (a *App) launchPersistentTask(draft *persistentTaskDraft) {
	route, err := a.sshRoute(draft.host)
	if err != nil {
		draft.failed = a.T("The saved SSH route has changed.")
		return
	}
	name := a.newTmuxSessionName()
	command := strings.TrimSpace(draft.command)
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	draft.cancel, draft.failed = cancel, ""
	go func() {
		defer cancel()
		pane, err := sshTransport.StartTmuxTask(ctx, route, knownHosts, verify, a.approveHostKey, name, command)
		a.update(func() {
			if a.persistentSSH.draft != draft {
				return
			}
			draft.cancel = nil
			if err != nil {
				draft.failed = a.T("Could not confirm that task %s started. Check tmux on the host.", name)
				return
			}
			a.persistentSSH.draft = nil
			a.Section = SectionPersistentSSH
			a.rememberPersistentSSH(name, route, pane)
		})
	}()
}

func (a *App) stopPersistentSSH() {
	workspace := &a.persistentSSH
	if workspace.poll != nil {
		workspace.poll.cancel()
		workspace.poll = nil
	}
	if workspace.scan != nil {
		workspace.scan.cancel()
		workspace.scan = nil
	}
	if workspace.draft != nil {
		if workspace.draft.cancel != nil {
			workspace.draft.cancel()
		}
		workspace.draft = nil
	}
}
