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
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/transport/proxmox"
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
	consoles    map[string]*proxmoxConsole
	visibleID   string
	suspended   bool
	savedQuery  string
}

type proxmoxSession struct {
	id             string
	config         domain.ProxmoxConnection
	client         *proxmox.Client
	tunnel         *ssh.Client
	request        *proxmoxRequest
	resources      []proxmox.Resource
	category       string
	query          string
	nodeFilter     string
	stateFilter    string
	tagFilter      string
	listPage       int
	selected       string
	showTasks      bool
	taskFilter     proxmox.TaskFilter
	tasks          []proxmox.Task
	logTask        *proxmox.Task
	log            proxmox.LogPage
	logOffset      int
	logFollow      bool
	logStatus      *proxmox.TaskStatus
	logScroll      ui.ScrollState
	logScrollReset bool
	logScrollTail  bool
	updated        time.Time
	timer          *time.Timer
	polling        bool
	retry          bool
	retries        int
	detail         proxmoxDetail
	power          map[string]*proxmoxPower
	powerFocus     string
	powerRefresh   bool
	confirmPower   proxmox.PowerAction
	notice         i18n.Message
}

type proxmoxRequest struct {
	cancel    context.CancelFunc
	quiet     bool
	reconnect bool
}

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
			config.GuestHosts, config.NodeHosts = nil, nil
		} else {
			config.GuestHosts = connections[index].GuestHosts
			config.NodeHosts = connections[index].NodeHosts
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
		if connection.NodeHostID == host.ID || hasProxmoxNodeHost(connection, host.ID) ||
			(connection.Endpoint == endpoint.String() && connection.JumpHostID == host.JumpHostID) {
			a.connectProxmox(connection)
			return
		}
	}
	workspace.draft = &domain.ProxmoxConnection{
		Name: host.Label, Endpoint: endpoint.String(), JumpHostID: host.JumpHostID, NodeHostID: host.ID,
	}
}

func hasProxmoxNodeHost(connection domain.ProxmoxConnection, hostID string) bool {
	for _, id := range connection.NodeHosts {
		if id == hostID {
			return true
		}
	}
	return false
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
	session.stopRefresh()
	for _, operation := range session.power {
		if operation.cancel != nil {
			operation.cancel()
		}
	}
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
	a.trackRecentConnection(id, proxmoxConnectionRef(config.ID))
	if err != nil {
		session.notice = i18n.M(err.Error())
		a.setSessionError(id, err.Error())
		return
	}
	a.startProxmoxConnection(session, false)
}

func dialProxmox(ctx context.Context, config domain.ProxmoxConnection, route desktopDial) (*proxmox.Client, *ssh.Client, error) {
	var tunnel *ssh.Client
	var dial func(context.Context, string, string) (net.Conn, error)
	if route != nil {
		var err error
		tunnel, err = route(ctx)
		if err != nil {
			return nil, nil, err
		}
		dial = tunnel.DialContext
	}
	client, err := proxmox.New(config, dial)
	if err != nil {
		closeProxmoxResources(nil, tunnel)
		return nil, nil, err
	}
	return client, tunnel, nil
}

func (a *App) startProxmoxConnection(session *proxmoxSession, reconnect bool) {
	session.cancelRequest()
	session.stopRefresh()
	session.retry = false
	id, config := session.id, session.config
	fail := func(notice i18n.Message, retry bool) {
		session.notice = notice
		session.retry = retry && session.retries < 3
		if session.retry {
			a.setSessionStatus(id, domain.SessionReconnecting)
		} else {
			a.setSessionError(id, notice.Text("en"))
		}
	}
	route, err := a.snapshotJump(config.JumpHostID)
	if err != nil {
		fail(i18n.M("Could not open the Proxmox SSH route: %s", a.T(err.Error())), false)
		return
	}
	if reconnect {
		a.setSessionStatus(id, domain.SessionReconnecting)
		session.retries++
	} else {
		a.setSessionStatus(id, domain.SessionConnecting)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	request := &proxmoxRequest{cancel: cancel, quiet: session.polling, reconnect: reconnect}
	session.request = request
	go func() {
		defer cancel()
		client, tunnel, err := dialProxmox(ctx, config, route)
		var resources []proxmox.Resource
		var notice i18n.Message
		if err != nil && route != nil {
			notice = i18n.M("Could not open the Proxmox SSH route: %s", err)
		}
		if err == nil {
			resources, err = client.Resources(ctx)
		}
		handedOff := false
		a.update(func() {
			if a.proxmox.sessions[id] != session || session.request != request {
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
				fail(notice, proxmoxConnectionLost(err) || isTemporaryProxmoxNetworkError(err))
				return
			}
			handedOff = true
			session.client, session.tunnel = client, tunnel
			session.retry, session.retries, session.notice = false, 0, i18n.Message{}
			session.applyResources(resources)
			a.setSessionStatus(id, domain.SessionConnected)
			switch {
			case session.logTask != nil:
				a.loadProxmoxLog(session, *session.logTask, session.logOffset)
			case session.showTasks:
				a.loadProxmoxTasks(session)
			default:
				a.loadProxmoxPermission(session)
			}
		})
		if !handedOff {
			closeProxmoxResources(client, tunnel)
		}
	}()
}

func proxmoxConnectionLost(err error) bool {
	return errors.Is(err, proxmox.ErrConnection) || errors.Is(err, context.DeadlineExceeded)
}

func isTemporaryProxmoxNetworkError(err error) bool {
	var networkError net.Error
	return errors.As(err, &networkError)
}

func (a *App) loseProxmoxConnection(session *proxmoxSession, err error) {
	session.cancelRequest()
	session.stopRefresh()
	closeProxmoxResources(session.client, session.tunnel)
	session.client, session.tunnel = nil, nil
	session.retry = proxmoxConnectionLost(err)
	session.notice = proxmoxNotice(err)
	if session.retry {
		a.setSessionStatus(session.id, domain.SessionReconnecting)
	} else {
		a.setSessionError(session.id, session.notice.Text("en"))
	}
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
	request := &proxmoxRequest{cancel: cancel, quiet: session.polling}
	session.request = request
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
				if proxmoxConnectionLost(err) || errors.Is(err, proxmox.ErrAuthentication) || errors.Is(err, proxmox.ErrTLS) {
					a.loseProxmoxConnection(session, err)
				}
				return
			}
			session.notice = i18n.Message{}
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
	if session.client == nil {
		return
	}
	runProxmoxRequest(a, session, session.client.Resources, func(resources []proxmox.Resource) {
		session.applyResources(resources)
		session.powerRefresh = false
		guest, ok := session.selectedResource()
		if ok && guest.GuestKey() != "" && !session.showTasks && session.logTask == nil &&
			time.Since(session.detail.permissionAt) >= 30*time.Second {
			a.loadProxmoxPermission(session)
		}
	})
}

func (s *proxmoxSession) applyResources(resources []proxmox.Resource) {
	s.resources, s.updated = resources, time.Now()
	if _, ok := s.selectedResource(); !ok && !s.showTasks && s.logTask == nil {
		s.selected, s.detail, s.confirmPower = "", proxmoxDetail{}, ""
	}
}

func (a *App) loadProxmoxTasks(session *proxmoxSession) {
	if session.client == nil {
		return
	}
	resource, _ := session.selectedResource()
	session.showTasks = true
	client, filter := session.client, session.taskFilter
	runProxmoxRequest(a, session, func(ctx context.Context) ([]proxmox.Task, error) {
		return client.FilteredTasks(ctx, resource.Node, resource.VMID, filter)
	}, func(tasks []proxmox.Task) {
		session.tasks = tasks
	})
}

func (a *App) loadProxmoxLog(session *proxmoxSession, task proxmox.Task, offset int) {
	if session.client == nil {
		return
	}
	if session.logTask == nil || session.logTask.UPID != task.UPID {
		session.log, session.logOffset, session.logStatus = proxmox.LogPage{}, 0, nil
		session.logScrollReset, session.logScrollTail = true, false
		session.logFollow = task.Running()
	} else if !session.logFollow && session.logOffset != offset {
		session.logScrollReset = true
	}
	session.logTask = &task
	client, follow := session.client, session.logFollow
	power := session.powerTask(task.UPID)
	track := power != nil && power.pending()
	type result struct {
		page   proxmox.LogPage
		offset int
		status *proxmox.TaskStatus
	}
	runProxmoxRequest(a, session, func(ctx context.Context) (result, error) {
		var status *proxmox.TaskStatus
		if follow || track {
			info, err := client.TaskStatus(ctx, task)
			if err == nil {
				status = &info
			} else if proxmoxConnectionLost(err) || errors.Is(err, proxmox.ErrAuthentication) || errors.Is(err, proxmox.ErrTLS) {
				return result{}, err
			}
		}
		page, err := client.TaskLog(ctx, task, offset)
		if err == nil && follow && page.Total >= 0 && page.Total <= int64(1<<30) {
			// Keep a bounded suffix of a running task, with older pages still
			// available after pausing follow mode.
			if tail := max(0, int(page.Total)-proxmox.LogPageSize); tail != offset {
				offset = tail
				page, err = client.TaskLog(ctx, task, offset)
			}
		}
		return result{page, offset, status}, err
	}, func(value result) {
		session.log, session.logOffset = value.page, value.offset
		if value.status != nil {
			session.logStatus = value.status
			a.applyProxmoxPowerStatus(session, task, *value.status)
		}
		if follow {
			session.logScrollTail = true
		}
	})
}

func (a *App) linkProxmoxGuest(session *proxmoxSession, guestKey, hostID string) {
	a.linkProxmoxHost(session, guestKey, hostID, false)
}

func (a *App) linkProxmoxHost(session *proxmoxSession, key, hostID string, node bool) {
	connections := slices.Clone(a.proxmox.connections)
	for i, connection := range connections {
		if !sameProxmoxTarget(connection, session.config) {
			continue
		}
		links := &connection.GuestHosts
		if node {
			links = &connection.NodeHosts
		}
		*links = maps.Clone(*links)
		if hostID == "" && !node {
			delete(*links, key)
		} else {
			if *links == nil {
				*links = make(map[string]string)
			}
			(*links)[key] = hostID
		}
		connections[i] = connection
		if a.saveProxmoxConnections(connections) {
			for _, tab := range a.proxmox.sessions {
				if sameProxmoxTarget(connection, tab.config) {
					tab.config.GuestHosts = connection.GuestHosts
					tab.config.NodeHosts = connection.NodeHosts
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

func (s *proxmoxSession) nodeHost(node string, legacy domain.Host) string {
	if id, exists := s.config.NodeHosts[node]; exists {
		return id
	}
	if legacy.ID != "" && proxmoxNodeMatchesHost(node, legacy) {
		return legacy.ID
	}
	return ""
}

func (a *App) openProxmoxSSH(host domain.Host, files bool) {
	id := a.openHostWithTmux(host, false, "")
	if session := a.sshSessions[id]; files && session != nil {
		session.openFiles = true
	}
}
