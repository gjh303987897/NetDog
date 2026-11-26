package domain

import (
	"fmt"
	"strings"
)

// SessionStatus is the lifecycle of an open session.
type SessionStatus string

const (
	SessionConnecting   SessionStatus = "connecting"
	SessionConnected    SessionStatus = "connected"
	SessionReconnecting SessionStatus = "reconnecting"
	SessionClosed       SessionStatus = "closed"
)

// SessionKind identifies workspaces that open independently of a saved host.
type SessionKind string

const (
	SessionDatabase       SessionKind = "database"
	SessionProxmox        SessionKind = "proxmox"
	SessionProxmoxConsole SessionKind = "proxmox-console"
)

// Session is a tab or terminal pane owned by the native shell.
type Session struct {
	ID             string        `json:"id"`
	Kind           SessionKind   `json:"kind,omitempty"`
	HostID         string        `json:"hostId"`
	Title          string        `json:"title"`
	CustomTitle    string        `json:"customTitle,omitempty"`
	RootID         string        `json:"rootId,omitempty"`
	Status         SessionStatus `json:"status"`
	Local          bool          `json:"local,omitempty"`
	ExitCode       *int          `json:"exitCode,omitempty"`
	Error          string        `json:"error,omitempty"`
	SSHSessionName string        `json:"sshSessionName,omitempty"`
	Desktop        Protocol      `json:"desktop,omitempty"`
}

func (s Session) IsTerminal() bool {
	return s.Kind == "" && s.Desktop == ""
}

// Restorable reports whether the tab can be reopened from the host vault.
func (s Session) Restorable() bool {
	return s.Kind == "" && s.Desktop != DesktopProxmox
}

// NormalizeSession applies safe display defaults.
func NormalizeSession(session Session) Session {
	session.Title = strings.TrimSpace(session.Title)
	if session.Title == "" {
		session.Title = "Terminal"
	}
	if session.Status == "" {
		session.Status = SessionConnecting
	}
	return session
}

// TabTitle uses the user's label when set, independently of terminal updates.
func (s Session) TabTitle() string {
	if custom := strings.TrimSpace(s.CustomTitle); custom != "" {
		return custom
	}
	return s.Title
}

// StatusLabel is the short status shown beside a tab or in the status bar.
func (s Session) StatusLabel() string {
	switch s.Status {
	case SessionConnected:
		return "Connected"
	case SessionReconnecting:
		return "Reconnecting"
	case SessionClosed:
		if s.Error != "" {
			return "Failed"
		}
		if s.ExitCode != nil {
			return fmt.Sprintf("Exited %d", *s.ExitCode)
		}
		return "Closed"
	default:
		return "Connecting"
	}
}

// Matches reports whether the session matches a case-insensitive query.
func (s Session) Matches(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return query == "" || strings.Contains(strings.ToLower(s.Title), query)
}
