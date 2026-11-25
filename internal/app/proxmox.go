package app

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/transport/proxmox"
	sshTransport "netdog/internal/transport/ssh"
)

type proxmoxWorkspace struct {
	loaded      bool
	loadError   error
	connections []domain.ProxmoxConnection
	draft       *domain.ProxmoxConnection
	picking     bool
	deleteID    string
	notice      i18n.Message
	sessions    map[string]*proxmoxSession
}

type proxmoxSession struct {
	id        string
	config    domain.ProxmoxConnection
	client    *proxmox.Client
	tunnel    *ssh.Client
	request   *proxmoxRequest
	resources []proxmox.Resource
	category  string
	query     string
	listPage  int
	selected  string
	showTasks bool
	tasks     []proxmox.Task
	logTask   *proxmox.Task
	log       proxmox.LogPage
	logOffset int
	notice    i18n.Message
}

type proxmoxRequest struct{ cancel context.CancelFunc }

func (a *App) loadProxmoxConnections() {
	workspace := &a.proxmox
	if a.store == nil || workspace.loaded {
		return
	}
	workspace.loaded = true
	workspace.connections, workspace.loadError = a.store.LoadProxmoxConnections()
}

func (a *App) saveProxmoxConnections(connections []domain.ProxmoxConnection) bool {
	workspace := &a.proxmox
	if workspace.loadError != nil {
		return false
	}
	if a.store == nil {
		workspace.notice = i18n.M("Could not save the Proxmox connection.")
		return false
	}
	if err := a.store.SaveProxmoxConnections(connections); err != nil {
		workspace.notice = i18n.M("Could not save the Proxmox connection.")
		return false
	}
	workspace.connections, workspace.notice = connections, i18n.Message{}
	return true
}

func (a *App) saveProxmoxDraft() {
	workspace := &a.proxmox
	config, err := workspace.draft.Normalize()
	if err == nil && config.CA != "" {
		err = proxmox.ValidateCA(config.CA)
	}
	if err != nil {
		workspace.notice = i18n.M(err.Error())
		return
	}
	connections := slices.Clone(workspace.connections)
	if config.ID == "" {
		config.ID = rand.Text()
		connections = append(connections, config)
	} else {
		index := slices.IndexFunc(connections, func(saved domain.ProxmoxConnection) bool { return saved.ID == config.ID })
		if index < 0 {
			return
		}
		if config.Endpoint != connections[index].Endpoint || config.JumpHostID != connections[index].JumpHostID {
			config.GuestHosts = nil
		} else {
			config.GuestHosts = connections[index].GuestHosts
		}
		connections[index] = config
	}
	if a.saveProxmoxConnections(connections) {
		workspace.draft = nil
	}
}

func (a *App) savedSSHHost(id string) (domain.Host, bool) {
	for _, host := range a.Hosts {
		if id != "" && host.ID == id && domain.NormalizeHost(host).Protocol == domain.ProtocolSSH {
			return host, true
		}
	}
	return domain.Host{}, false
}

func isProxmoxHost(host domain.Host) bool {
	return host.Protocol == domain.ProtocolSSH &&
		(host.IconOS("") == domain.HostOSProxmox || host.DetectedOS == domain.HostOSProxmox)
}

func (a *App) openProxmoxHost(host domain.Host) {
	a.loadProxmoxConnections()
	a.CloseSFTP()
	a.Section = SectionProxmox
	workspace := &a.proxmox
	workspace.draft, workspace.deleteID, workspace.notice = nil, "", i18n.Message{}
	workspace.picking = false
	if workspace.loadError != nil {
		return
	}
	endpoint, err := domain.ProxmoxEndpoint(host.Hostname)
	if err != nil {
		workspace.notice = i18n.M(err.Error())
		return
	}
	for _, connection := range workspace.connections {
		if connection.NodeHostID == host.ID || (connection.Endpoint == endpoint.String() && connection.JumpHostID == host.JumpHostID) {
			a.connectProxmox(connection)
			return
		}
	}
	workspace.draft = &domain.ProxmoxConnection{
		Name: host.Label, Endpoint: endpoint.String(), JumpHostID: host.JumpHostID, NodeHostID: host.ID,
	}
}

func (a *App) chooseProxmoxCA() {
	workspace := &a.proxmox
	if workspace.picking || workspace.draft == nil {
		return
	}
	workspace.picking = true
	draft, parent, title, mobile := workspace.draft, a.Window, a.T("Import Proxmox CA certificate"), a.mobile != nil
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title})
		var pem string
		switch {
		case err != nil:
			err = errors.New("Could not open the certificate file picker.")
		case len(paths) != 0:
			if mobile {
				defer os.Remove(paths[0])
			}
			pem, err = readProxmoxCA(paths[0])
		}
		a.update(func() {
			if workspace.draft != draft {
				return
			}
			workspace.picking = false
			if err != nil {
				workspace.notice = i18n.M(err.Error())
			} else if pem != "" {
				draft.CA, workspace.notice = pem, i18n.Message{}
			}
		})
	}()
}

func readProxmoxCA(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("Could not read the Proxmox CA certificate.")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("Could not read the Proxmox CA certificate.")
	}
	data, err := io.ReadAll(io.LimitReader(file, domain.ProxmoxMaxCABytes+1))
	if err != nil {
		return "", errors.New("Could not read the Proxmox CA certificate.")
	}
	if len(data) > domain.ProxmoxMaxCABytes {
		return "", errors.New("The Proxmox CA certificate file is too large.")
	}
	return string(data), proxmox.ValidateCA(string(data))
}

func (a *App) disconnectProxmox(id string) {
	session := a.proxmox.sessions[id]
	if session == nil {
		return
	}
	delete(a.proxmox.sessions, id)
	session.cancelRequest()
	closeProxmoxResources(session.client, session.tunnel)
}

func closeProxmoxResources(client *proxmox.Client, tunnel *ssh.Client) {
	if client != nil {
		client.Close()
	}
	if tunnel != nil {
		_ = tunnel.Close()
	}
}

func (a *App) connectProxmox(config domain.ProxmoxConnection) {
	workspace := &a.proxmox
	config, err := config.Normalize()
	if config.Name == "" {
		config.Name = a.T("Proxmox VE")
	}
	id := a.newSessionID()
	session := &proxmoxSession{id: id, config: config, category: "guests"}
	workspace.sessions[id], workspace.notice = session, i18n.Message{}
	a.addSessionTab(domain.Session{ID: id, Kind: domain.SessionProxmox, Title: config.Name})
	fail := func(notice i18n.Message) {
		session.notice = notice
		a.setSessionError(id, notice.Text("en"))
	}
	if err != nil {
		fail(i18n.M(err.Error()))
		return
	}
	var route []domain.Host
	if config.JumpHostID != "" {
		host, available := a.savedSSHHost(config.JumpHostID)
		if !available {
			fail(i18n.M("Unavailable jump host"))
			return
		}
		route, err = a.sshRoute(host)
		if err != nil {
			fail(i18n.M("Could not open the Proxmox SSH route: %s", a.T(err.Error())))
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	request := &proxmoxRequest{cancel: cancel}
	session.request = request
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	go func() {
		defer cancel()
		var tunnel *ssh.Client
		var dial func(context.Context, string, string) (net.Conn, error)
		var client *proxmox.Client
		var resources []proxmox.Resource
		var notice i18n.Message
		var err error
		if len(route) != 0 {
			tunnel, err = sshTransport.DialClientRouteWithApproval(ctx, route, known, verify, a.approveHostKey)
			if err == nil {
				dial = tunnel.DialContext
			} else {
				notice = i18n.M("Could not open the Proxmox SSH route: %s", err)
			}
		}
		if err == nil {
			client, err = proxmox.New(config, dial)
		}
		if err == nil {
			resources, err = client.Resources(ctx)
		}
		handedOff := false
		a.update(func() {
			if workspace.sessions[id] != session || session.request != request {
				return
			}
			session.request = nil
			if ctx.Err() != nil {
				err, notice = ctx.Err(), i18n.Message{}
			}
			if err != nil {
				if notice.Empty() {
					notice = proxmoxNotice(err)
				}
				fail(notice)
				return
			}
			handedOff = true
			session.client, session.tunnel, session.resources = client, tunnel, resources
			a.setSessionStatus(id, domain.SessionConnected)
		})
		if !handedOff {
			closeProxmoxResources(client, tunnel)
		}
	}()
}

func proxmoxNotice(err error) i18n.Message {
	var httpError proxmox.HTTPError
	switch {
	case errors.Is(err, context.Canceled):
		return i18n.M("Proxmox request canceled.")
	case errors.Is(err, context.DeadlineExceeded):
		return i18n.M("The Proxmox request timed out.")
	case errors.As(err, &httpError):
		return i18n.M("Proxmox returned HTTP %d.", httpError.Status)
	default:
		return i18n.M(err.Error())
	}
}

func (s *proxmoxSession) cancelRequest() {
	if s.request != nil {
		s.request.cancel()
		s.request = nil
	}
}

func runProxmoxRequest[T any](a *App, session *proxmoxSession, query func(context.Context) (T, error), consume func(T)) {
	session.cancelRequest()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	request := &proxmoxRequest{cancel: cancel}
	session.request, session.notice = request, i18n.Message{}
	go func() {
		defer cancel()
		result, err := query(ctx)
		a.update(func() {
			if a.proxmox.sessions[session.id] != session || session.request != request {
				return
			}
			session.request = nil
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			if err != nil {
				session.notice = proxmoxNotice(err)
				return
			}
			consume(result)
		})
	}()
}

func proxmoxResourceKey(resource proxmox.Resource) string {
	if key := resource.GuestKey(); key != "" {
		return key
	}
	return resource.ID
}

func (s *proxmoxSession) selectedResource() (proxmox.Resource, bool) {
	for _, resource := range s.resources {
		if s.selected != "" && proxmoxResourceKey(resource) == s.selected {
			return resource, true
		}
	}
	return proxmox.Resource{}, false
}

func (a *App) refreshProxmoxInventory(session *proxmoxSession) {
	runProxmoxRequest(a, session, session.client.Resources, func(resources []proxmox.Resource) {
		session.resources = resources
		if _, ok := session.selectedResource(); !ok {
			session.selected = ""
		}
	})
}

func (a *App) loadProxmoxTasks(session *proxmoxSession) {
	resource, _ := session.selectedResource()
	session.showTasks = true
	runProxmoxRequest(a, session, func(ctx context.Context) ([]proxmox.Task, error) {
		return session.client.Tasks(ctx, resource.Node, resource.VMID)
	}, func(tasks []proxmox.Task) {
		session.tasks = tasks
	})
}

func (a *App) loadProxmoxLog(session *proxmoxSession, task proxmox.Task, offset int) {
	if session.logTask == nil || session.logTask.UPID != task.UPID {
		session.log, session.logOffset = proxmox.LogPage{}, 0
	}
	session.logTask = &task
	runProxmoxRequest(a, session, func(ctx context.Context) (proxmox.LogPage, error) {
		return session.client.TaskLog(ctx, task, offset)
	}, func(page proxmox.LogPage) {
		session.log, session.logOffset = page, offset
	})
}

func (a *App) linkProxmoxGuest(session *proxmoxSession, guestKey, hostID string) {
	connections := slices.Clone(a.proxmox.connections)
	for i, connection := range connections {
		if !sameProxmoxTarget(connection, session.config) {
			continue
		}
		connection.GuestHosts = maps.Clone(connection.GuestHosts)
		if hostID == "" {
			delete(connection.GuestHosts, guestKey)
		} else {
			if connection.GuestHosts == nil {
				connection.GuestHosts = make(map[string]string)
			}
			connection.GuestHosts[guestKey] = hostID
		}
		connections[i] = connection
		if a.saveProxmoxConnections(connections) {
			for _, tab := range a.proxmox.sessions {
				if sameProxmoxTarget(connection, tab.config) {
					tab.config.GuestHosts = connection.GuestHosts
				}
			}
		} else {
			session.notice = a.proxmox.notice
		}
		return
	}
	session.notice = i18n.M("The saved Proxmox connection changed. Reconnect to change guest links.")
}

func sameProxmoxTarget(a, b domain.ProxmoxConnection) bool {
	return a.ID == b.ID && a.Endpoint == b.Endpoint && a.JumpHostID == b.JumpHostID
}

func (a *App) openProxmoxSSH(host domain.Host, files bool) {
	id := a.openHostWithTmux(host, false, "")
	if session := a.sshSessions[id]; files && session != nil {
		session.openFiles = true
	}
}
