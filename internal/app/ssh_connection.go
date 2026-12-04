package app

import (
	"net"
	"strconv"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

type sshConnectionProgress struct {
	sshTransport.TerminalProgress
	logs     []i18n.Message
	showLogs bool
}

func sshEndpoint(host domain.Host) string {
	return net.JoinHostPort(host.Hostname, strconv.Itoa(host.Port))
}

func (p *sshConnectionProgress) record(event sshTransport.TerminalProgress, host domain.Host) {
	previous := p.TerminalProgress
	p.TerminalProgress = event
	if len(p.logs) > 0 && previous.Stage == event.Stage && previous.Hop == event.Hop {
		return
	}
	address := sshEndpoint(host)
	var line i18n.Message
	switch event.Stage {
	case sshTransport.TerminalConnecting:
		line = i18n.M("Connecting to %s…", address)
	case sshTransport.TerminalHandshaking:
		line = i18n.M("TCP connected to %s.", address)
	case sshTransport.TerminalAuthenticated:
		line = i18n.M("SSH authentication succeeded on %s.", address)
	case sshTransport.TerminalOpeningShell:
		line = i18n.M("Opening the terminal on %s…", address)
	}
	const maxLogs = 64
	if len(p.logs) == maxLogs {
		copy(p.logs, p.logs[1:])
		p.logs = p.logs[:maxLogs-1]
	}
	p.logs = append(p.logs, line)
}
