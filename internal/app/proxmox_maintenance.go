package app

import (
	"context"
	"errors"
	"time"

	"netdog/internal/transport/proxmox"
)

type proxmoxPower struct {
	guest     proxmox.Resource
	action    proxmox.PowerAction
	started   time.Time
	cancel    context.CancelFunc
	task      proxmox.Task
	status    *proxmox.TaskStatus
	uncertain bool
	checked   time.Time
}

func (p *proxmoxPower) pending() bool {
	return p.cancel != nil || p.uncertain || p.task.UPID != "" && (p.status == nil || p.status.Running())
}

func (s *proxmoxSession) powerTask(upid string) *proxmoxPower {
	for _, operation := range s.power {
		if upid != "" && operation.task.UPID == upid {
			return operation
		}
	}
	return nil
}

func (s *proxmoxSession) nextPowerCheck() *proxmoxPower {
	var next *proxmoxPower
	for _, operation := range s.power {
		if !operation.pending() || operation.cancel != nil {
			continue
		}
		if s.logFollow && s.logTask != nil && s.logTask.UPID == operation.task.UPID {
			continue
		}
		if next == nil || operation.checked.Before(next.checked) {
			next = operation
		}
	}
	return next
}

func (s *proxmoxSession) stopRefresh() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (a *App) reconcileProxmoxRefresh() {
	for _, s := range a.proxmox.sessions {
		if !a.proxmoxVisible(s) {
			s.stopRefresh()
			if s.request != nil && s.request.quiet {
				if s.request.reconnect {
					s.retry = true
					s.retries = max(0, s.retries-1)
				}
				s.cancelRequest()
			}
			continue
		}
		if s.timer == nil && s.request == nil && (s.client != nil || s.retry) {
			a.scheduleProxmoxRefresh(s)
		}
	}
}

func (a *App) scheduleProxmoxRefresh(s *proxmoxSession) {
	delay := 15 * time.Second
	switch {
	case s.retry:
		delay = time.Second << s.retries
	case s.logTask != nil && s.logFollow && (s.logStatus == nil || s.logStatus.Running()),
		s.powerRefresh, s.nextPowerCheck() != nil:
		delay = 3 * time.Second
	case s.showTasks:
		delay = 8 * time.Second
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		a.update(func() {
			if s.timer != timer {
				return
			}
			s.timer = nil
			if a.proxmox.sessions[s.id] != s || !a.proxmoxVisible(s) || s.request != nil {
				return
			}
			s.polling = true
			a.pollProxmox(s)
			s.polling = false
		})
	})
	s.timer = timer
}

func (a *App) proxmoxVisible(s *proxmoxSession) bool {
	return a.Window != nil && !a.proxmox.suspended && a.proxmox.visibleID == s.id && a.Active == s.id &&
		a.Section == SectionHosts && !a.hostEditor && !a.keyEditor && !a.sftpOpen &&
		a.Window.IsVisible() && a.Window.IsFocused()
}

// SetProxmoxSuspended pauses API polling when the mobile app goes into the
// background, where MyGo's front window can still report keyboard focus.
func (a *App) SetProxmoxSuspended(suspended bool) {
	a.update(func() {
		a.proxmox.suspended = suspended
		a.reconcileProxmoxRefresh()
	})
}

func (a *App) pollProxmox(s *proxmoxSession) {
	if s.client == nil {
		if s.retry {
			a.startProxmoxConnection(s, true)
		}
		return
	}
	if s.powerRefresh || time.Since(s.updated) >= 15*time.Second {
		a.refreshProxmoxInventory(s)
		return
	}
	if p := s.nextPowerCheck(); p != nil && time.Since(p.checked) >= 5*time.Second {
		a.checkProxmoxPower(s, p)
		return
	}
	switch {
	case s.logTask != nil:
		if s.logFollow && (s.logStatus == nil || s.logStatus.Running()) {
			a.loadProxmoxLog(s, *s.logTask, s.logOffset)
		}
	case s.showTasks:
		a.loadProxmoxTasks(s)
	}
}

func (a *App) proxmoxPowerBusy(s *proxmoxSession, guestKey string) bool {
	for _, tab := range a.proxmox.sessions {
		operation := tab.power[guestKey]
		if tab.config.Endpoint == s.config.Endpoint && tab.config.JumpHostID == s.config.JumpHostID &&
			operation != nil && operation.pending() {
			return true
		}
	}
	return false
}

func (a *App) submitProxmoxPower(s *proxmoxSession, guest proxmox.Resource, action proxmox.PowerAction) {
	key := guest.GuestKey()
	if s.client == nil || !s.detail.canPower || !action.Allowed(guest) || a.proxmoxPowerBusy(s, key) {
		return
	}
	client := s.client
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	p := &proxmoxPower{guest: guest, action: action, cancel: cancel}
	if s.power == nil {
		s.power = make(map[string]*proxmoxPower)
	}
	s.power[key], s.powerFocus = p, key
	s.confirmPower = ""
	s.stopRefresh()
	go func() {
		defer cancel()
		current, err := client.ResolveGuest(ctx, guest)
		var started time.Time
		var task proxmox.Task
		if err == nil && !action.Allowed(current) {
			err = proxmox.ErrGuestState
		}
		if err == nil {
			var granted bool
			granted, err = client.GuestCanPower(ctx, current)
			if err == nil && !granted {
				err = proxmox.ErrPermission
			}
		}
		if err == nil {
			started = time.Now()
			task, err = client.GuestPower(ctx, current, action)
		}
		a.update(func() {
			if a.proxmox.sessions[s.id] != s || s.power[key] != p {
				return
			}
			p.cancel = nil
			s.stopRefresh()
			if err == nil {
				p.guest, p.started, p.task = current, started, task
				return
			}
			var httpErr proxmox.HTTPError
			maybeSubmitted := proxmoxConnectionLost(err) || errors.Is(err, proxmox.ErrResponse) ||
				errors.Is(err, proxmox.ErrResponseSize) || errors.As(err, &httpErr) && httpErr.Status >= 500
			if !started.IsZero() && maybeSubmitted {
				p.guest, p.started, p.uncertain = current, started, true
			} else {
				delete(s.power, key)
				s.notice = proxmoxNotice(err)
				if errors.Is(err, proxmox.ErrPermission) && s.selected == guest.GuestKey() {
					s.detail.canPower = false
				}
			}
			if s.client == client && proxmoxConnectionLost(err) {
				a.loseProxmoxConnection(s, err)
			}
		})
	}()
}

func (a *App) checkProxmoxPower(s *proxmoxSession, p *proxmoxPower) {
	client := s.client
	if p == nil || client == nil || p.cancel != nil {
		return
	}
	p.checked = time.Now()
	if p.uncertain {
		guest, action, started, token := p.guest, p.action, p.started, s.config.TokenID
		type reconciliation struct {
			task      proxmox.Task
			resources []proxmox.Resource
			taskError error
		}
		runProxmoxRequest(a, s, func(ctx context.Context) (reconciliation, error) {
			resources, err := client.Resources(ctx)
			if err != nil {
				return reconciliation{}, err
			}
			// PVE records the task on the node that received it, even if the
			// guest has moved by the time we inspect the inventory.
			tasks, err := client.Tasks(ctx, guest.Node, guest.VMID)
			if err != nil {
				if proxmoxConnectionLost(err) || errors.Is(err, proxmox.ErrAuthentication) || errors.Is(err, proxmox.ErrTLS) {
					return reconciliation{}, err
				}
				return reconciliation{resources: resources, taskError: err}, nil
			}
			task, _ := proxmox.MatchPowerTask(tasks, guest, action, token, started)
			return reconciliation{task: task, resources: resources}, nil
		}, func(result reconciliation) {
			s.applyResources(result.resources)
			if result.taskError != nil {
				s.notice = proxmoxNotice(result.taskError)
			}
			if result.task.UPID != "" && s.power[guest.GuestKey()] == p {
				p.task, p.uncertain = result.task, false
			}
		})
		return
	}
	task := p.task
	if task.UPID == "" {
		return
	}
	runProxmoxRequest(a, s, func(ctx context.Context) (proxmox.TaskStatus, error) {
		return client.TaskStatus(ctx, task)
	}, func(status proxmox.TaskStatus) {
		a.applyProxmoxPowerStatus(s, task, status)
	})
}

func (a *App) applyProxmoxPowerStatus(s *proxmoxSession, task proxmox.Task, status proxmox.TaskStatus) {
	p := s.powerTask(task.UPID)
	if p == nil {
		return
	}
	wasPending := p.pending()
	p.status = &status
	if wasPending && !p.pending() {
		// A successful HA worker may only have queued an instruction. Keep
		// inventory updates separate from its exit status.
		s.powerRefresh = true
		s.stopRefresh()
		s.polling = true
		a.refreshProxmoxInventory(s)
		s.polling = false
	}
}
