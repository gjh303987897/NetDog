package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"time"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

// sshSession and its pending dial are owned by the app state lock. Each dial
// snapshots its options so background work never reads mutable UI state.
type sshSession struct {
	route           []domain.Host
	waitingForKey   bool
	tmux            string
	pty             *sshPTY
	dial            *sshDial
	connection      *sshConnectionProgress
	message         i18n.Message
	tmuxUnavailable bool
	tmuxUsed        bool
	attachOnly      bool
	cleaningTmux    bool
	openFiles       bool
	latency         []sshTransport.LatencySample
	latencyDisplay  atomic.Pointer[sshLatencyDisplay]
	retryAt         time.Time
	retryAttempt    int
	retryLimit      int
	restoredAt      time.Time
}

type sshLatencyDisplay struct {
	interval time.Duration
	changed  chan struct{}
}

type sshDial struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (a *App) startSSHSession(id string, host domain.Host) {
	route, err := a.sshRoute(host)
	if err != nil {
		a.setSessionError(id, err.Error())
		return
	}
	s := &sshSession{route: route}
	if tab, ok := a.session(id); ok && sshTransport.ValidTmuxSessionName(tab.SSHSessionName) {
		s.tmux = tab.SSHSessionName
		if record, found := a.findPersistentSSH(s.tmux); found {
			s.attachOnly = record.Pane != ""
			if record.RouteKey != persistentRouteKey(route) {
				a.setSessionError(id, a.T("The saved SSH route has changed."))
				return
			}
		}
	}
	a.sshSessions[id] = s
	a.dialSSHSession(id, s, false)
}

func (a *App) newTmuxSessionName() string {
	for {
		hash := sha256.Sum256([]byte(rand.Text()))
		name := "netdog-" + hex.EncodeToString(hash[:4])
		_, used := a.findPersistentSSH(name)
		for _, current := range a.Sessions {
			if current.SSHSessionName == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
	}
}

func (a *App) dialSSHSession(id string, s *sshSession, automatic bool) {
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	var approve sshTransport.HostKeyApprover = func(ctx context.Context, key sshTransport.HostKeyChallenge) error {
		return a.requestHostTrust(ctx, id, key)
	}
	attempts, seconds := 1, 180
	s.waitingForKey = false
	s.retryAt, s.restoredAt = time.Time{}, time.Time{}
	s.retryAttempt, s.retryLimit = 0, 0
	if automatic {
		attempts, seconds = a.Settings.SSHReconnectLimits()
		approve = nil // A background reconnect may only use existing trust.
		a.setSessionStatus(id, domain.SessionReconnecting)
		s.message = i18n.M("Waiting to reconnect SSH…")
	} else {
		a.setSessionStatus(id, domain.SessionConnecting)
		s.message = i18n.Message{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	dial := &sshDial{cancel: cancel, done: make(chan struct{})}
	s.dial = dial
	pty := s.pty
	tmux := s.tmux
	attachOnly := s.attachOnly
	var report func(sshTransport.TerminalProgress)
	if !automatic && pty == nil {
		deadline, _ := ctx.Deadline()
		progress := &sshConnectionProgress{
			TerminalProgress: sshTransport.TerminalProgress{Hop: 1, Deadline: deadline},
			showLogs:         s.connection != nil && s.connection.showLogs,
		}
		s.connection = progress
		report = func(event sshTransport.TerminalProgress) {
			a.update(func() {
				if a.sshSessions[id] == s && s.dial == dial {
					progress.record(event, s.route[event.Hop-1])
				}
			})
		}
	}
	go func() {
		defer cancel()
		defer close(dial.done)
		var conn *sshTransport.Conn
		var err error
		for attempt := 1; attempt <= attempts; attempt++ {
			if automatic {
				delay := 500 * time.Millisecond << min(attempt-1, 4)
				retryAt := time.Now().Add(delay)
				if end, ok := ctx.Deadline(); ok && end.Before(retryAt) {
					retryAt = end
				}
				a.update(func() {
					if a.sshSessions[id] == s && s.dial == dial {
						s.retryAt, s.retryAttempt, s.retryLimit = retryAt, attempt, attempts
					}
				})
				backoff := time.NewTimer(time.Until(retryAt))
				select {
				case <-ctx.Done():
					backoff.Stop()
				case <-backoff.C:
				}
				if ctx.Err() != nil {
					break
				}
				a.update(func() {
					if a.sshSessions[id] == s && s.dial == dial {
						s.retryAt = time.Time{}
						s.message = i18n.M("Reconnecting SSH (%d/%d)…", attempt, attempts)
					}
				})
			}
			options := sshTransport.TerminalOptions{TmuxName: tmux, TmuxAttachOnly: attachOnly, OnProgress: report}
			if pty != nil {
				options.Cols, options.Rows = pty.size()
			}
			call := ctx
			finish := func() {}
			if automatic {
				call, finish = context.WithTimeout(ctx, 20*time.Second)
			}
			conn, err = sshTransport.DialTerminal(call, s.route, knownHosts, verify, approve, options)
			finish()
			if err == nil {
				break
			}
			if !automatic || !sshTransport.RetryableTerminalDialError(err) {
				break
			}
		}
		deadline := ctx.Err()
		adopted := false
		a.update(func() {
			if a.sshSessions[id] != s || s.dial != dial {
				return
			}
			s.dial = nil
			s.retryAt = time.Time{}
			if deadline != nil && (err == nil || sshTransport.RetryableTerminalDialError(err)) {
				err = deadline
			}
			if err != nil {
				s.message = i18n.Message{}
				switch {
				case errors.Is(err, sshTransport.ErrHostKeyRejected):
					a.setSessionError(id, sshTransport.ErrHostKeyRejected.Error())
				case errors.Is(err, errSSHUnlockRequired):
					s.waitingForKey = true
					s.message = i18n.M("SSH reconnection is paused until you unlock the key.")
					a.setSessionStatus(id, domain.SessionReconnecting)
				case errors.Is(err, context.Canceled):
					s.waitingForKey = pty != nil && !automatic
					if s.waitingForKey {
						s.message = i18n.M("SSH reconnection is paused until you unlock the key.")
						a.setSessionStatus(id, domain.SessionReconnecting)
					} else {
						a.setSessionError(id, "SSH key unlock canceled.")
					}
				case errors.Is(deadline, context.DeadlineExceeded) || (!automatic && errors.Is(err, context.DeadlineExceeded)):
					a.setSessionError(id, "SSH connection timed out.")
				case automatic && sshTransport.RetryableTerminalDialError(err):
					s.message = i18n.M("SSH retry limit reached.")
					a.setSessionError(id, err.Error())
				default:
					a.setSessionError(id, err.Error())
				}
				a.reconcileMonitor()
				return
			}
			adopted = a.attachSSHConnection(id, s, conn)
		})
		if conn != nil && !adopted {
			_ = conn.Close()
		}
	}()
}

func (a *App) attachSSHConnection(id string, s *sshSession, conn *sshTransport.Conn) bool {
	reconnect := s.pty != nil
	if !reconnect {
		highlight := a.newTerminalHighlight(id, s.route[len(s.route)-1].ID, s.route[len(s.route)-1].TerminalLogRules, false)
		s.pty = newSSHPTY(a.terminalEncodingSelection(id), func(data []byte) {
			if highlight.output.Feed(data) {
				a.refresh()
			}
		}, func(ended *sshTransport.Conn, code int, hasCode, lost bool) {
			a.update(func() { a.sshTerminalEnded(id, s, ended, code, hasCode, lost) })
		})
		if a.mobile != nil {
			a.attachMobileTerminal(id, s.pty)
		} else if !a.attachDesktopTerminal(id, s.pty) {
			s.pty = nil
			delete(a.terminalHighlights, id)
			return false
		}
	}
	if !s.pty.attach(conn, reconnect) {
		return false
	}
	s.connection = nil
	a.sessionConns[id] = conn
	route := conn.Route()
	s.latency = make([]sshTransport.LatencySample, len(route))
	if s.latencyDisplay.Load() == nil {
		s.latencyDisplay.Store(&sshLatencyDisplay{changed: make(chan struct{})})
	}
	go conn.MonitorLatencyWithDisplay(10*time.Second, 5*time.Second, func() (time.Duration, <-chan struct{}) {
		display := s.latencyDisplay.Load()
		return display.interval, display.changed
	}, func(sample sshTransport.LatencySample) {
		a.update(func() {
			if a.sshSessions[id] == s && a.sessionConns[id] == conn && s.latencyDisplay.Load().interval != 0 {
				s.latency[sample.Hop] = sample
			}
		})
	})
	a.probeSavedHostOS(conn, route)
	a.activateTransfers(a.transferRoute(route))
	a.setSessionStatus(id, domain.SessionConnected)
	if reconnect {
		s.restoredAt = time.Now()
	}
	if s.openFiles {
		s.openFiles = false
		if a.Section == SectionHosts && a.Active == id {
			a.openFileManager(id)
		}
	}
	s.message = i18n.Message{}
	s.tmuxUnavailable = conn.TmuxUnavailable()
	s.tmuxUsed = s.tmuxUsed || (s.tmux != "" && !s.tmuxUnavailable)
	if s.tmuxUsed {
		a.rememberPersistentSSH(s.tmux, s.route, "")
	}
	a.reconcileMonitor()
	return true
}

func (a *App) sshTerminalEnded(id string, s *sshSession, conn *sshTransport.Conn, code int, hasCode, lost bool) {
	if a.sshSessions[id] != s || a.sessionConns[id] != conn {
		return
	}
	delete(a.sessionConns, id)
	if highlight := a.terminalHighlights[id]; highlight != nil {
		highlight.output.Reset()
	}
	if a.mobile != nil {
		if term := a.mobile.terminals[id]; term != nil {
			term.input, term.ctrl = "", false
		}
	}
	if lost {
		if a.Settings.SSHAutoReconnect && !s.cleaningTmux {
			a.dialSSHSession(id, s, true)
		} else {
			a.setSessionError(id, "SSH connection lost.")
		}
	} else if hasCode {
		a.setSessionClosed(id, code)
	} else {
		a.setSessionStatus(id, domain.SessionClosed)
		s.message = i18n.M("The SSH session ended.")
	}
	a.reconcileMonitor()
}

func (a *App) stopSSHReconnect(id string, s *sshSession) {
	if s.dial != nil {
		s.dial.cancel()
		s.dial = nil
	}
	s.waitingForKey = false
	s.retryAt = time.Time{}
	a.setSessionStatus(id, domain.SessionClosed)
	s.message = i18n.M("SSH reconnection canceled.")
}

func (a *App) closeSSHSession(id string) {
	if s := a.sshSessions[id]; s != nil {
		delete(a.sshSessions, id)
		if s.dial != nil {
			s.dial.cancel()
		}
		if s.pty != nil {
			go s.pty.Close()
		}
	}
}
