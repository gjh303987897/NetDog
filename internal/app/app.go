package app

import (
	"context"
	"fmt"
	"path"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/ai"
	"netcatty/internal/domain"
	"netcatty/internal/i18n"
	"netcatty/internal/plugins"
	"netcatty/internal/store"
	"netcatty/internal/theme"
	externalTransport "netcatty/internal/transport/external"
	serialTransport "netcatty/internal/transport/serial"
	sftptransport "netcatty/internal/transport/sftp"
	sshTransport "netcatty/internal/transport/ssh"
	telnetTransport "netcatty/internal/transport/telnet"
)

// Section identifies a primary vault destination.
type Section string

const (
	SectionHosts      Section = "hosts"
	SectionKeychain   Section = "keychain"
	SectionSnippets   Section = "snippets"
	SectionPorts      Section = "port-forwarding"
	SectionKnownHosts Section = "known-hosts"
	SectionPlugins    Section = "plugins"
	SectionSettings   Section = "settings"
	SectionStorage    Section = "storage"
)

// App is the native shell state. It lives for the lifetime of the window.
type App struct {
	storage storageWorkspace
	Window  *mygo.Window

	Section              Section
	Query                string
	Selected             string
	Hosts                []domain.Host
	Sessions             []domain.Session
	Active               string
	focusedTerminal      string
	splitTrees           map[string]*domain.Pane
	Dark                 bool
	Settings             domain.Settings
	settingsShortcuts    bool
	shortcutEdit         shortcutEditor
	shortcutError        i18n.Message
	shortcutErrorAction  domain.ShortcutAction
	pendingTerminalFocus string
	focusedFileManager   string
	pendingFileFocus     string
	language             atomic.Pointer[string]
	Keys                 []domain.SSHKey
	Snippets             []domain.Snippet
	Known                []domain.KnownHost
	Ports                []domain.PortForward

	windowPlatform     string
	windowButtonsTheme mygo.ThemeSource
	windowButtonsSide  titleBarSide
	nativeGlass        bool
	revealedTab        string
	sessionTabScroll   ui.ScrollState

	portMu     sync.Mutex
	portRuns   map[string]*portRuntime
	portStatus map[string]i18n.Message
	portErrors map[string]string

	confirmCloseID  string
	stateMu         sync.Mutex
	inView          atomic.Bool
	nextSession     atomic.Uint64
	terminals       map[string]*terminal.Terminal
	sessionConns    map[string]*sshTransport.Conn
	themeDark       bool
	themePlatform   string
	themeGlass      bool
	themePrefs      ui.Preferences
	theme           *ui.Theme
	colors          theme.Palette
	store           *store.Store
	saveErr         error
	notice          i18n.Message
	hostEditor      bool
	editingHost     string
	hostDraft       domain.Host
	hostTestStatus  i18n.Message
	hostTestFailed  bool
	hostTesting     bool
	keyEditor       bool
	editingKey      string
	keyDraft        domain.SSHKey
	keyErr          string
	keyFileName     string
	keyEncrypted    bool
	keyImporting    bool
	keyEditVersion  uint64
	portEditor      bool
	editingPort     string
	portDraft       domain.PortForward
	portErr         string
	knownHostsPath  string
	sftpOpen        bool
	sftpClient      *sftptransport.Client
	sftpPath        string
	sftpEntries     []sftptransport.Entry
	sftpSelected    string
	sftpSelectedDir bool
	sftpPreview     string
	sftpError       string
	sftpNotice      string
	sftpLoading     bool
	transferMu      sync.Mutex
	transfers       []domain.Transfer
	nextTransfer    atomic.Uint64
	transferStop    chan struct{}
	transferWake    chan struct{}
	syncMu          sync.Mutex
	syncStatus      i18n.Message
	syncError       string
	syncing         bool
	syncStop        chan struct{}
	aiMu            sync.Mutex
	aiOpen          bool
	aiRunning       bool
	aiMessages      []ai.Message
	aiPrompt        string
	aiStop          chan struct{}
	Plugins         *plugins.Manager
	updateMu        sync.Mutex
	updateStatus    i18n.Message
	pendingUpdate   *mygo.Update
	monitorOpen     bool
	monitorPercent  float32
	monitorData     map[string]monitorState
	monitorRun      *monitorRun
	pluginViews     map[string]*pluginView
	bridge          *bridge

	pluginCandidate       *domain.Plugin
	pluginInstallPath     string
	pluginBusy            bool
	pluginError           string
	pluginNotice          i18n.Message
	pluginRemoveID        string
	pluginQuery           string
	pluginFilter          int
	pluginDetailsID       string
	terminalExtensions    map[string]*terminalExtension
	fileManagers          map[string]*fileManagerPane
	pluginMarkdownOptions markdown.Options
}

// New returns an empty shell. Saved data is restored by AttachStore.
func New() *App {
	return &App{
		Section:            SectionHosts,
		Settings:           domain.DefaultSettings(),
		windowPlatform:     runtime.GOOS,
		terminals:          make(map[string]*terminal.Terminal),
		sessionConns:       make(map[string]*sshTransport.Conn),
		splitTrees:         make(map[string]*domain.Pane),
		portRuns:           make(map[string]*portRuntime),
		portStatus:         make(map[string]i18n.Message),
		portErrors:         make(map[string]string),
		transferStop:       make(chan struct{}),
		transferWake:       make(chan struct{}, 1),
		monitorPercent:     50,
		monitorData:        make(map[string]monitorState),
		pluginViews:        make(map[string]*pluginView),
		terminalExtensions: make(map[string]*terminalExtension),
		fileManagers:       make(map[string]*fileManagerPane),
	}
}

// VisibleHosts filters the vault by the current query.
func (a *App) VisibleHosts() []domain.Host {
	out := make([]domain.Host, 0, len(a.Hosts))
	for _, host := range a.Hosts {
		if host.Matches(a.Query) {
			out = append(out, host)
		}
	}
	return out
}

// OpenHost creates a native terminal session for a host.
func (a *App) OpenHost(host domain.Host) {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	host = a.resolveHostCredentials(domain.NormalizeHost(host))
	id := a.newSessionID()
	session := domain.NormalizeSession(domain.Session{
		ID:     id,
		HostID: host.ID,
		Title:  host.Label,
		Status: domain.SessionConnecting,
		Local:  host.Protocol == domain.ProtocolLocal,
	})
	a.Sessions = append(a.Sessions, session)
	a.Active = id
	a.pendingTerminalFocus = id
	a.Section = SectionHosts
	a.startHostSession(id, host)
	a.persist()
}

// newSessionID also checks restored tabs, whose IDs predate this process.
func (a *App) newSessionID() string {
	for {
		id := fmt.Sprintf("session-%d", a.nextSession.Add(1))
		if _, exists := a.session(id); !exists {
			return id
		}
	}
}

func (a *App) startHostSession(id string, host domain.Host) {
	if host.JumpHostID != "" && host.Protocol != domain.ProtocolSSH {
		a.setSessionError(id, domain.ErrJumpHostProtocol.Error())
		return
	}
	switch host.Protocol {
	case domain.ProtocolLocal:
		a.createLocalTerminal(id)
	case domain.ProtocolTelnet:
		go a.openTelnetSession(id, host)
	case domain.ProtocolSerial:
		go a.openSerialSession(id, host)
	case domain.ProtocolMosh:
		go a.openExternalSession(id, host, domain.ProtocolMosh)
	case domain.ProtocolET:
		go a.openExternalSession(id, host, domain.ProtocolET)
	case domain.ProtocolSSH:
		route, err := a.sshRoute(host)
		if err != nil {
			a.setSessionError(id, err.Error())
			return
		}
		go a.openRemoteSession(id, route)
	default:
		a.setSessionError(id, a.T("Unsupported protocol: %s", host.Protocol))
	}
}

func (a *App) openExternalSession(id string, host domain.Host, protocol domain.Protocol) {
	var command externalTransport.Command
	var err error
	if protocol == domain.ProtocolMosh {
		command, err = externalTransport.BuildMosh(host)
	} else {
		command, err = externalTransport.BuildET(host)
	}
	if err != nil {
		a.update(func() { a.setSessionError(id, err.Error()) })
		return
	}
	a.update(func() {
		if _, exists := a.session(id); !exists {
			return
		}
		options := a.terminalOptions(id)
		options.Command = append([]string{command.Path}, command.Args...)
		options.OnTitle = func(title string) { a.update(func() { a.renameSession(id, title) }) }
		options.OnExit = func(code int) { a.update(func() { a.setSessionClosed(id, code) }) }
		term, err := terminal.New(options)
		if err != nil {
			a.setSessionError(id, err.Error())
			return
		}
		a.terminals[id] = term
		a.watchTerminalExtensions(id, term)
		a.setSessionStatus(id, domain.SessionConnected)
	})
}

// SplitSession splits a pane and opens the same host beside it.
func (a *App) SplitSession(id string, direction domain.SplitDirection) {
	switch direction {
	case domain.SplitVertical:
		a.SplitSessionToward(id, domain.PaneRight)
	case domain.SplitHorizontal:
		a.SplitSessionToward(id, domain.PaneDown)
	}
}

// SplitSessionToward adds a terminal in the selected direction within this tab.
func (a *App) SplitSessionToward(id string, direction domain.PaneDirection) {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	session, ok := a.session(id)
	if !ok {
		return
	}
	var host domain.Host
	found := false
	for _, candidate := range a.Hosts {
		if candidate.ID == session.HostID {
			host = a.resolveHostCredentials(candidate)
			found = true
			break
		}
	}
	if !found {
		if !session.Local {
			a.notice = i18n.M("The host for this session no longer exists.")
			return
		}
		host = domain.Host{ID: session.HostID, Label: session.Title, Protocol: domain.ProtocolLocal}
	}
	rootID := session.RootID
	if rootID == "" {
		rootID = session.ID
	}
	root := a.splitTrees[rootID]
	if root == nil {
		root = &domain.Pane{SessionID: rootID}
	}
	newID := a.newSessionID()
	if !domain.SplitPaneToward(&root, id, newID, direction) {
		return
	}
	a.splitTrees[rootID] = root
	child := domain.NormalizeSession(domain.Session{
		ID: newID, HostID: host.ID, Title: host.Label, RootID: rootID,
		Status: domain.SessionConnecting, Local: host.Protocol == domain.ProtocolLocal,
	})
	a.Sessions = append(a.Sessions, child)
	a.Active = newID
	a.pendingTerminalFocus = newID
	a.startHostSession(newID, host)
	_ = a.persist()
}

func (a *App) createLocalTerminal(id string) {
	options := a.terminalOptions(id)
	options.OnTitle = func(title string) {
		a.update(func() {
			a.renameSession(id, title)
		})
	}
	options.OnExit = func(code int) {
		a.update(func() {
			a.setSessionClosed(id, code)
		})
	}
	term, err := terminal.New(options)
	if err != nil {
		a.setSessionError(id, err.Error())
		return
	}
	a.setSessionStatus(id, domain.SessionConnected)
	a.terminals[id] = term
	a.watchTerminalExtensions(id, term)
}

func (a *App) openRemoteSession(id string, route []domain.Host) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a.stateMu.Lock()
	knownHosts := a.knownHostsPath
	verify := a.Settings.VerifyHostKeys
	a.stateMu.Unlock()
	conn, err := sshTransport.DialRouteWithApproval(ctx, route, knownHosts, verify, a.approveHostKey)
	if err != nil {
		a.update(func() {
			a.setSessionError(id, err.Error())
		})
		return
	}
	a.openConnection(id, conn)
}

func (a *App) openTelnetSession(id string, host domain.Host) {
	address, err := telnetTransport.Address(host.Hostname, host.Port)
	if err != nil {
		a.update(func() { a.setSessionError(id, err.Error()) })
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := telnetTransport.Dial(ctx, address)
	if err != nil {
		a.update(func() { a.setSessionError(id, err.Error()) })
		return
	}
	a.openConnection(id, conn)
}

func (a *App) openSerialSession(id string, host domain.Host) {
	conn, err := serialTransport.Dial(context.Background(), host)
	if err != nil {
		a.update(func() { a.setSessionError(id, err.Error()) })
		return
	}
	a.openConnection(id, conn)
}

func (a *App) openConnection(id string, conn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
}) {
	a.update(func() {
		if _, exists := a.session(id); !exists {
			_ = conn.Close()
			return
		}
		options := a.terminalOptions(id)
		options.Conn = conn
		options.OnTitle = func(title string) {
			a.update(func() { a.renameSession(id, title) })
		}
		options.OnExit = func(code int) {
			a.update(func() {
				a.setSessionClosed(id, code)
			})
		}
		term, err := terminal.New(options)
		if err != nil {
			_ = conn.Close()
			a.setSessionError(id, err.Error())
			return
		}
		a.terminals[id] = term
		a.watchTerminalExtensions(id, term)
		if ssh, ok := conn.(*sshTransport.Conn); ok {
			a.sessionConns[id] = ssh
		}
		a.setSessionStatus(id, domain.SessionConnected)
	})
}

func (a *App) terminalOptions(id string) terminal.Options {
	theme := terminal.LightTheme()
	if a.Dark {
		theme = terminal.DarkTheme()
	}
	return terminal.Options{
		Theme:      theme,
		DarkTheme:  terminal.DarkTheme(),
		Font:       terminal.Font{Size: a.Settings.TerminalFontSize},
		Scrollback: a.Settings.ScrollbackLines * 200,
		Env:        []string{"NETCATTY_SESSION=" + id},
		OnNotify:   func(title, body string) { a.terminalPluginNotification(id, title, body) },
	}
}

func (a *App) setSessionStatus(id string, status domain.SessionStatus) {
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions[i].Status = status
			return
		}
	}
}

func (a *App) setSessionClosed(id string, code int) {
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions[i].Status = domain.SessionClosed
			a.Sessions[i].ExitCode = &code
			return
		}
	}
}

func (a *App) setSessionError(id, message string) {
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions[i].Status = domain.SessionClosed
			a.Sessions[i].Error = message
			return
		}
	}
}

// OpenLocalTerminal opens the built-in local shell host.
func (a *App) OpenLocalTerminal() {
	for _, host := range a.Hosts {
		if host.Protocol == domain.ProtocolLocal {
			a.OpenHost(host)
			return
		}
	}
	a.OpenHost(domain.NormalizeHost(domain.Host{ID: "local", Label: a.T("Local Terminal"), Protocol: domain.ProtocolLocal}))
}

// CloseSession closes a native terminal and chooses the nearest remaining tab.
func (a *App) CloseSession(id string) {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	session, found := a.session(id)
	if !found {
		return
	}
	activeInWorkspace := a.Active == id
	if active, ok := a.session(a.Active); ok && active.RootID == id {
		activeInWorkspace = true
	}
	if session.RootID != "" {
		root := a.splitTrees[session.RootID]
		next, removed := domain.RemovePane(root, id)
		if removed {
			if next == nil || next.Leaf() {
				delete(a.splitTrees, session.RootID)
			} else {
				a.splitTrees[session.RootID] = next
			}
			a.closeTerminal(id)
			a.removeSession(id)
			if a.Active == id {
				if remaining := domain.PaneSessions(next); len(remaining) > 0 {
					a.Active = remaining[0]
				} else {
					a.Active = session.RootID
				}
			}
			_ = a.persist()
		}
		return
	}
	if root := a.splitTrees[id]; root != nil {
		for _, childID := range domain.PaneSessions(root) {
			if childID != id {
				a.closeTerminal(childID)
				a.removeSession(childID)
			}
		}
		delete(a.splitTrees, id)
	}
	index := -1
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	a.closeTerminal(id)
	a.Sessions = append(a.Sessions[:index], a.Sessions[index+1:]...)
	if activeInWorkspace {
		switch {
		case len(a.Sessions) == 0:
			a.Active = ""
		case index >= len(a.Sessions):
			a.Active = a.Sessions[len(a.Sessions)-1].ID
		default:
			a.Active = a.Sessions[index].ID
		}
	}
	_ = a.persist()
}

func (a *App) closeTerminal(id string) {
	if a.pendingTerminalFocus == id {
		a.pendingTerminalFocus = ""
	}
	a.closeFileManager(id)
	a.closeTerminalExtensions(id)
	a.stopMonitor(id)
	delete(a.monitorData, id)
	delete(a.sessionConns, id)
	if term := a.terminals[id]; term != nil {
		delete(a.terminals, id)
		go term.Close()
	}
}

func (a *App) removeSession(id string) {
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions = append(a.Sessions[:i], a.Sessions[i+1:]...)
			return
		}
	}
}

// CloseAll releases every terminal when the window goes away.
func (a *App) CloseAll() {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	a.stopMonitor("")
	a.CloseSFTP()
	a.StopAllPortForwards()
	a.StopAutoSync()
	a.StopBridge()
	a.disconnectStorage()
	for id := range a.fileManagers {
		a.closeFileManager(id)
	}
	if a.Plugins != nil {
		a.Plugins.StopAll()
	}
	for id, term := range a.terminals {
		a.closeTerminalExtensions(id)
		delete(a.terminals, id)
		delete(a.sessionConns, id)
		go term.Close()
	}
	for id := range a.terminalExtensions {
		a.closeTerminalExtensions(id)
	}
	a.Sessions = nil
	a.Active = ""
	a.focusedTerminal = ""
	a.pendingTerminalFocus = ""
	a.focusedFileManager = ""
	a.pendingFileFocus = ""
	a.splitTrees = make(map[string]*domain.Pane)
	a.monitorData = make(map[string]monitorState)
}

// BeginNewHost opens an empty host editor.
func (a *App) BeginNewHost() {
	a.Section = SectionHosts
	a.hostDraft = domain.Host{Protocol: domain.ProtocolSSH, Port: 22}
	a.editingHost = ""
	a.hostEditor = true
	a.hostTestStatus = i18n.Message{}
	a.hostTestFailed = false
	a.Selected = ""
}

// EditHost opens the editor for a saved host.
func (a *App) EditHost(id string) {
	for _, host := range a.Hosts {
		if host.ID != id {
			continue
		}
		a.hostDraft = host
		a.Section = SectionHosts
		a.editingHost = id
		a.hostEditor = true
		a.hostTestStatus = i18n.Message{}
		a.hostTestFailed = false
		a.Selected = id
		return
	}
}

// CancelHostEditor discards the current draft.
func (a *App) CancelHostEditor() {
	a.hostEditor = false
	a.editingHost = ""
	a.hostDraft = domain.Host{}
	a.hostTestStatus = i18n.Message{}
	a.hostTestFailed = false
	a.hostTesting = false
}

// SaveHostEditor validates and persists the host draft.
func (a *App) SaveHostEditor() error {
	if a.hostDraft.Hostname == "" {
		return fmt.Errorf("hostname is required")
	}
	host := domain.NormalizeHost(a.hostDraft)
	if host.ID == "" {
		host.ID = fmt.Sprintf("host-%d-%d", time.Now().UnixMilli(), a.nextSession.Add(1))
	}
	if err := a.validateHostRoute(host); err != nil {
		return err
	}
	if a.editingHost == "" {
		a.Hosts = append(a.Hosts, host)
	} else {
		found := false
		for i := range a.Hosts {
			if a.Hosts[i].ID == a.editingHost {
				a.Hosts[i] = host
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("host no longer exists")
		}
	}
	a.Selected = host.ID
	a.hostEditor = false
	a.editingHost = ""
	a.hostTestStatus = i18n.Message{}
	a.hostTestFailed = false
	return a.persist()
}

// TestHostDraft checks the host editor credentials without opening a terminal.
func (a *App) TestHostDraft() {
	host := a.resolveHostCredentials(domain.NormalizeHost(a.hostDraft))
	var route []domain.Host
	if host.Protocol == domain.ProtocolSSH || host.JumpHostID != "" {
		var err error
		route, err = a.sshRoute(host)
		if err != nil {
			a.hostTestStatus = i18n.M(err.Error())
			a.hostTestFailed = true
			return
		}
	}
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	a.hostTesting = true
	a.hostTestStatus = i18n.M("Connecting...")
	a.hostTestFailed = false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		status, err := a.testHostConnection(ctx, host, knownHosts, verify, route...)
		a.update(func() {
			a.hostTesting = false
			if err != nil {
				a.hostTestStatus = i18n.M(err.Error())
				a.hostTestFailed = true
				return
			}
			a.hostTestStatus = status
		})
	}()
}

func (a *App) testHostConnection(ctx context.Context, host domain.Host, knownHosts string, verify bool, route ...domain.Host) (i18n.Message, error) {
	switch host.Protocol {
	case domain.ProtocolSSH:
		if len(route) == 0 {
			route = []domain.Host{host}
		}
		client, err := sshTransport.DialClientRouteWithApproval(ctx, route, knownHosts, verify, a.approveHostKey)
		if err != nil {
			return i18n.Message{}, err
		}
		_ = client.Close()
		return i18n.M("Connected to %s as %s", host.Address(), host.Username), nil
	case domain.ProtocolTelnet:
		address, err := telnetTransport.Address(host.Hostname, host.Port)
		if err != nil {
			return i18n.Message{}, err
		}
		conn, err := telnetTransport.Dial(ctx, address)
		if err != nil {
			return i18n.Message{}, err
		}
		_ = conn.Close()
		return i18n.M("Telnet connection opened."), nil
	case domain.ProtocolSerial:
		conn, err := serialTransport.Dial(ctx, host)
		if err != nil {
			return i18n.Message{}, err
		}
		_ = conn.Close()
		return i18n.M("Serial device opened."), nil
	case domain.ProtocolMosh, domain.ProtocolET:
		var err error
		if host.Protocol == domain.ProtocolMosh {
			_, err = externalTransport.BuildMosh(host)
		} else {
			_, err = externalTransport.BuildET(host)
		}
		return i18n.M("Client available. Open a terminal to test the remote connection."), err
	case domain.ProtocolLocal:
		return i18n.M("Open a local terminal to test the shell."), nil
	default:
		return i18n.Message{}, fmt.Errorf("unsupported protocol: %s", host.Protocol)
	}
}

func (a *App) resolveHostCredentials(host domain.Host) domain.Host {
	if host.IdentityFileID == "" || host.PrivateKey != "" {
		return host
	}
	for _, key := range a.Keys {
		if key.ID != host.IdentityFileID {
			continue
		}
		host.PrivateKey = key.PrivateKey
		if host.Passphrase == "" {
			host.Passphrase = key.Passphrase
		}
		break
	}
	return host
}

// DeleteHost removes a saved host.
func (a *App) DeleteHost(id string) {
	for _, host := range a.Hosts {
		if host.JumpHostID == id && id != "" {
			a.notice = i18n.M("This host is used as a jump host. Update dependent hosts before deleting it.")
			return
		}
	}
	for i := range a.Hosts {
		if a.Hosts[i].ID != id {
			continue
		}
		a.Hosts = append(a.Hosts[:i], a.Hosts[i+1:]...)
		if a.Selected == id {
			a.Selected = ""
		}
		if a.editingHost == id {
			a.CancelHostEditor()
		}
		_ = a.persist()
		return
	}
}

func (a *App) AddKey() {
	a.BeginNewKey()
}

func (a *App) DeleteKey(id string) {
	for i := range a.Keys {
		if a.Keys[i].ID == id {
			a.Keys = append(a.Keys[:i], a.Keys[i+1:]...)
			_ = a.persist()
			return
		}
	}
}

// BeginNewKey opens an empty identity editor.
func (a *App) BeginNewKey() {
	a.keyEditVersion++
	a.keyFileName, a.keyEncrypted, a.keyImporting = "", false, false
	a.keyDraft = domain.SSHKey{Label: a.T("New key")}
	a.editingKey = ""
	a.keyErr = ""
	a.keyEditor = true
}

// EditKey opens an identity editor.
func (a *App) EditKey(id string) {
	for _, key := range a.Keys {
		if key.ID == id {
			a.keyEditVersion++
			a.keyFileName, a.keyEncrypted, a.keyImporting = "", false, false
			a.keyDraft = key
			a.editingKey = id
			a.keyErr = ""
			a.keyEditor = true
			return
		}
	}
}

// CancelKeyEditor discards identity edits.
func (a *App) CancelKeyEditor() {
	a.keyEditVersion++
	a.keyFileName, a.keyEncrypted, a.keyImporting = "", false, false
	a.keyEditor = false
	a.editingKey = ""
	a.keyDraft = domain.SSHKey{}
	a.keyErr = ""
}

// SaveKeyEditor validates and persists an identity.
func (a *App) SaveKeyEditor() error {
	key := a.keyDraft
	key.Label = strings.TrimSpace(key.Label)
	if key.Label == "" {
		return fmt.Errorf("identity label is required")
	}
	// Keep unchanged legacy ciphertext and imported metadata editable. New
	// credentials, including file imports, must be verified before saving.
	changed := a.editingKey == ""
	for _, existing := range a.Keys {
		if existing.ID == a.editingKey {
			changed = key.PrivateKey != existing.PrivateKey ||
				key.PublicKey != existing.PublicKey || key.Passphrase != existing.Passphrase
			break
		}
	}
	if changed {
		var err error
		key, err = domain.PrepareSSHKey(key)
		if err != nil {
			return err
		}
	}
	if key.ID == "" {
		key.ID = fmt.Sprintf("key-%d", time.Now().UnixMilli())
	}
	previous := a.Keys
	a.Keys = append([]domain.SSHKey(nil), a.Keys...)
	if a.editingKey == "" {
		a.Keys = append(a.Keys, key)
	} else {
		found := false
		for i := range a.Keys {
			if a.Keys[i].ID == a.editingKey {
				a.Keys[i] = key
				found = true
				break
			}
		}
		if !found {
			a.Keys = previous
			return fmt.Errorf("identity no longer exists")
		}
	}
	if err := a.persist(); err != nil {
		a.Keys = previous
		return err
	}
	a.CancelKeyEditor()
	return nil
}

// AddSnippet adds an empty reusable command.
func (a *App) AddSnippet() {
	id := fmt.Sprintf("snippet-%d", time.Now().UnixMilli())
	a.Snippets = append(a.Snippets, domain.Snippet{ID: id, Label: a.T("New snippet"), Command: "echo hello"})
	_ = a.persist()
}

func (a *App) DeleteSnippet(id string) {
	for i := range a.Snippets {
		if a.Snippets[i].ID == id {
			a.Snippets = append(a.Snippets[:i], a.Snippets[i+1:]...)
			_ = a.persist()
			return
		}
	}
}

// RunSnippet sends a snippet to the active terminal.
func (a *App) RunSnippet(id string) bool {
	term := a.terminals[a.Active]
	if term == nil {
		return false
	}
	for _, snippet := range a.Snippets {
		if snippet.ID == id {
			term.Send([]byte(snippet.Command + "\r"))
			return true
		}
	}
	return false
}

// AddKnownHost adds a trusted-host placeholder.
func (a *App) AddKnownHost() {
	id := fmt.Sprintf("known-%d", time.Now().UnixMilli())
	a.Known = append(a.Known, domain.KnownHost{ID: id, Hostname: "example.net", Port: 22})
	_ = a.persist()
}

func (a *App) DeleteKnownHost(id string) {
	for i := range a.Known {
		if a.Known[i].ID == id {
			a.Known = append(a.Known[:i], a.Known[i+1:]...)
			_ = a.persist()
			return
		}
	}
}

func (a *App) AddPortForward() {
	a.BeginNewPortForward()
}

func (a *App) DeletePortForward(id string) {
	a.StopPortForward(id)
	for i := range a.Ports {
		if a.Ports[i].ID == id {
			a.Ports = append(a.Ports[:i], a.Ports[i+1:]...)
			_ = a.persist()
			return
		}
	}
}

// BeginNewPortForward opens an empty forward editor.
func (a *App) BeginNewPortForward() {
	a.portDraft = domain.PortForward{Label: a.T("New forward"), LocalPort: 8080, RemoteHost: "127.0.0.1", RemotePort: 80}
	for _, host := range a.Hosts {
		if host.Protocol != domain.ProtocolLocal {
			a.portDraft.HostID = host.ID
			break
		}
	}
	a.editingPort = ""
	a.portErr = ""
	a.portEditor = true
}

// EditPortForward opens a forward editor.
func (a *App) EditPortForward(id string) {
	for _, port := range a.Ports {
		if port.ID == id {
			a.portDraft = port
			a.editingPort = id
			a.portErr = ""
			a.portEditor = true
			return
		}
	}
}

// CancelPortEditor discards forward edits.
func (a *App) CancelPortEditor() {
	a.portEditor = false
	a.editingPort = ""
	a.portDraft = domain.PortForward{}
	a.portErr = ""
}

// SavePortEditor validates and persists a forward.
func (a *App) SavePortEditor() error {
	forward := a.portDraft
	forward.Label = strings.TrimSpace(forward.Label)
	forward.RemoteHost = strings.TrimSpace(forward.RemoteHost)
	if forward.Label == "" {
		return fmt.Errorf("forward label is required")
	}
	if forward.HostID == "" {
		return fmt.Errorf("choose an SSH host")
	}
	if err := validateForward(forward); err != nil {
		return err
	}
	if forward.ID == "" {
		forward.ID = fmt.Sprintf("port-%d", time.Now().UnixMilli())
	}
	if a.editingPort == "" {
		a.Ports = append(a.Ports, forward)
	} else {
		found := false
		for i := range a.Ports {
			if a.Ports[i].ID == a.editingPort {
				a.Ports[i] = forward
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("forward no longer exists")
		}
	}
	a.CancelPortEditor()
	return a.persist()
}

// OpenSFTP connects the file browser for a remote host.
func (a *App) OpenSFTP(hostID string) {
	var host domain.Host
	found := false
	for _, candidate := range a.Hosts {
		if candidate.ID == hostID {
			host = candidate
			found = true
			break
		}
	}
	if !found || !hasSSHService(host) {
		return
	}
	a.Section = SectionHosts
	a.CloseSFTP()
	a.sftpOpen = true
	route, err := a.sshRoute(host)
	if err != nil {
		a.sftpError = err.Error()
		return
	}
	a.sftpLoading = true
	a.sftpError = ""
	a.sftpPreview = ""
	a.transferMu.Lock()
	a.transferStop = make(chan struct{})
	a.transferWake = make(chan struct{}, 1)
	a.transferMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		a.stateMu.Lock()
		knownHosts := a.knownHostsPath
		verify := a.Settings.VerifyHostKeys
		a.stateMu.Unlock()
		client, err := sftptransport.DialRouteWithApproval(ctx, route, knownHosts, verify, a.approveHostKey)
		if err != nil {
			a.update(func() {
				a.sftpLoading = false
				a.sftpError = err.Error()
			})
			return
		}
		home, err := client.Home()
		if err != nil {
			client.Close()
			a.update(func() {
				a.sftpLoading = false
				a.sftpError = err.Error()
			})
			return
		}
		a.update(func() {
			a.sftpClient = client
			a.loadSFTP(home)
			a.startTransferWorker(client)
		})
	}()
}

// CloseSFTP closes the file browser and its transport.
func (a *App) CloseSFTP() {
	a.transferMu.Lock()
	if a.transferStop != nil {
		close(a.transferStop)
		a.transferStop = nil
	}
	a.transferMu.Unlock()
	if a.sftpClient != nil {
		_ = a.sftpClient.Close()
	}
	a.sftpOpen = false
	a.sftpClient = nil
	a.sftpPath = ""
	a.sftpEntries = nil
	a.sftpSelected = ""
	a.sftpSelectedDir = false
	a.sftpPreview = ""
	a.sftpError = ""
	a.sftpNotice = ""
	a.sftpLoading = false
}

// SFTPUp navigates to the parent directory.
func (a *App) SFTPUp() {
	if a.sftpPath == "" || a.sftpPath == "/" {
		return
	}
	a.loadSFTP(path.Dir(a.sftpPath))
}

// SFTPOpen opens a directory or previews a file.
func (a *App) SFTPOpen(entry sftptransport.Entry) {
	if entry.Dir {
		a.sftpSelected = ""
		a.sftpSelectedDir = false
		a.loadSFTP(entry.Path)
		return
	}
	data, err := a.sftpClient.Read(entry.Path, 1<<20)
	if err != nil {
		a.sftpError = err.Error()
		return
	}
	a.sftpSelected = entry.Path
	a.sftpSelectedDir = false
	a.sftpPreview = string(data)
	a.sftpError = ""
}

func (a *App) loadSFTP(dir string) {
	if a.sftpClient == nil {
		return
	}
	a.sftpLoading = true
	go func() {
		entries, err := a.sftpClient.List(dir)
		a.update(func() {
			a.sftpLoading = false
			if err != nil {
				a.sftpError = err.Error()
				return
			}
			a.sftpPath = dir
			a.sftpEntries = entries
			a.sftpError = ""
			a.sftpNotice = ""
			a.sftpSelected = ""
			a.sftpSelectedDir = false
			a.sftpPreview = ""
		})
	}()
}

// SFTPRefresh reloads the current remote directory.
func (a *App) SFTPRefresh() {
	if a.sftpPath != "" {
		a.loadSFTP(a.sftpPath)
	}
}

// SFTPUpload asks for local files and queues them into the current directory.
func (a *App) SFTPUpload() {
	if a.sftpClient == nil || a.sftpPath == "" {
		return
	}
	dir := a.sftpPath
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.Window,
			Title:    a.T("Upload to %s", dir),
			Multiple: true,
		})
		if err != nil {
			a.setSFTPError(err)
			return
		}
		a.QueueUpload(paths, dir)
	}()
}

// SFTPUploadFolder asks for a local folder and queues it recursively.
func (a *App) SFTPUploadFolder() {
	if a.sftpClient == nil || a.sftpPath == "" {
		return
	}
	dir := a.sftpPath
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    a.Window,
			Title:     a.T("Upload folder to %s", dir),
			Directory: true,
		})
		if err != nil {
			a.setSFTPError(err)
			return
		}
		a.QueueUpload(paths, dir)
	}()
}

// SFTPDownload asks for a destination and queues the selected entry.
func (a *App) SFTPDownload() {
	if a.sftpClient == nil || a.sftpSelected == "" {
		return
	}
	remote := a.sftpSelected
	client := a.sftpClient
	go func() {
		if a.sftpSelectedDir {
			target, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:    a.Window,
				Title:     a.T("Download %s", path.Base(remote)),
				Directory: true,
			})
			if err != nil {
				a.setSFTPError(err)
				return
			}
			if len(target) > 0 {
				a.QueueDownloadDir(client, remote, target[0])
			}
			return
		}
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      a.Window,
			Title:       a.T("Download %s", path.Base(remote)),
			DefaultPath: path.Base(remote),
		})
		if err != nil {
			a.setSFTPError(err)
			return
		}
		if target != "" {
			a.QueueDownload(remote, target)
		}
	}()
}

func (a *App) setSFTPError(err error) {
	a.update(func() {
		a.sftpLoading = false
		a.sftpError = err.Error()
	})
}

// SelectSession changes the active terminal tab.
func (a *App) SelectSession(id string) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Active = id
	a.pendingTerminalFocus = id
	a.Section = SectionHosts
	a.reconcileMonitor()
}

func (a *App) session(id string) (domain.Session, bool) {
	for _, session := range a.Sessions {
		if session.ID == id {
			return session, true
		}
	}
	return domain.Session{}, false
}

func (a *App) renameSession(id, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions[i].Title = title
			return
		}
	}
}

func (a *App) update(fn func()) {
	if a.Window == nil && !mygo.App.IsReady() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
		fn()
		return
	}
	mygo.RunOnMain(func() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
		fn()
		if a.Window != nil {
			a.Window.Invalidate()
		}
	})
}

func (a *App) lockStateIfNeeded() func() {
	if a.inView.Load() {
		return func() {}
	}
	a.stateMu.Lock()
	return a.stateMu.Unlock
}

// AttachStore restores persisted state and enables saving.
func (a *App) AttachStore(s *store.Store) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	state, found, err := s.Load()
	if err != nil {
		return err
	}
	// A failed load or migration must not enable later writes from the empty
	// startup state, which could overwrite the user's original vault.
	a.store = s
	if found {
		a.Section = parseSection(state.Section)
		a.Selected = state.Selected
		a.Hosts = state.Hosts
		a.Settings = state.Settings
		a.ApplyLanguage()
		a.Keys = state.Keys
		a.Snippets = state.Snippets
		a.Known = state.Known
		a.Ports = state.Ports
		if state.Settings.RestoreSessions && len(state.OpenTabs) > 0 {
			a.Sessions = state.OpenTabs
			a.splitTrees = state.Layouts
			if a.splitTrees == nil {
				a.splitTrees = make(map[string]*domain.Pane)
			}
			// A damaged or obsolete layout falls back to separate tabs.
			for i := range a.Sessions {
				session := &a.Sessions[i]
				if session.RootID != "" && a.splitTrees[session.RootID] == nil {
					session.RootID = ""
				}
			}
			a.Active = a.Sessions[0].ID
			for _, session := range a.Sessions {
				if session.RootID == "" {
					a.Active = session.ID
					break
				}
			}
			for i := range a.Sessions {
				a.Sessions[i].Status = domain.SessionConnecting
				a.Sessions[i].Error = ""
				a.Sessions[i].ExitCode = nil
			}
		}
	}
	a.StartAutoSync()
	if err := a.persist(); err != nil {
		return err
	}
	if len(a.Sessions) > 0 {
		for i, session := range a.Sessions {
			found := false
			for _, host := range a.Hosts {
				if host.ID == session.HostID {
					a.Sessions[i].Local = host.Protocol == domain.ProtocolLocal
					a.startHostSession(session.ID, host)
					found = true
					break
				}
			}
			if !found {
				if session.Local {
					a.startHostSession(session.ID, domain.Host{ID: session.HostID, Label: session.Title, Protocol: domain.ProtocolLocal})
				} else {
					a.setSessionError(session.ID, "The saved host no longer exists.")
				}
			}
		}
	}
	return nil
}

// SetKnownHostsPath sets the OpenSSH known_hosts file used for verification.
func (a *App) SetKnownHostsPath(path string) {
	a.knownHostsPath = path
}

// SetPlugins attaches the WASM-only plugin runtime.
func (a *App) SetPlugins(manager *plugins.Manager) {
	a.Plugins = manager
}

func (a *App) approveHostKey(hostname, keyType, fingerprint string) bool {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  a.Window,
		Type:    mygo.MessageWarning,
		Title:   a.T("Unknown host key"),
		Message: a.T("Trust the key for %s?", hostname),
		Detail:  keyType + "\n" + fingerprint,
		Buttons: []string{a.T("Trust and connect"), a.T("Cancel")},
	})
	return err == nil && result.Button == 0
}

// SaveError returns the most recent persistence failure.
func (a *App) SaveError() error {
	return a.saveErr
}

// Import replaces the host list from a Netcatty export file.
func (a *App) Import(path string) (int, error) {
	if a.store == nil {
		return 0, fmt.Errorf("native state is not attached")
	}
	count, err := a.store.ImportNetcatty(path)
	if err != nil {
		return 0, err
	}
	state, _, err := a.store.Load()
	if err != nil {
		return 0, err
	}
	a.Section = SectionHosts
	a.Selected = ""
	a.Hosts = state.Hosts
	return count, nil
}

func (a *App) persist() error {
	if a.store == nil {
		return nil
	}
	err := a.store.Save(store.State{
		Section:  string(a.Section),
		Selected: a.Selected,
		Hosts:    a.Hosts,
		Settings: a.Settings,
		Keys:     a.Keys,
		Snippets: a.Snippets,
		Known:    a.Known,
		Ports:    a.Ports,
		OpenTabs: append([]domain.Session(nil), a.Sessions...),
		Layouts:  a.splitTrees,
	})
	a.saveErr = err
	return err
}

func (a *App) appearance(dark bool) (*ui.Theme, theme.Palette) {
	return a.appearanceWithPreferences(dark, ui.Preferences{})
}

func (a *App) appearanceWithPreferences(dark bool, prefs ui.Preferences) (*ui.Theme, theme.Palette) {
	glass := a.glassAppearance()
	if !glass {
		prefs = ui.Preferences{}
	}
	if a.theme == nil || a.themeDark != dark || a.themePlatform != a.windowPlatform || a.themeGlass != glass || a.themePrefs != prefs {
		a.themeDark = dark
		a.themePlatform = a.windowPlatform
		a.themeGlass = glass
		a.themePrefs = prefs
		a.theme = theme.ForStyle(dark, glass)
		a.colors = theme.ColorsForStyle(dark, glass)
		if glass {
			a.theme = a.theme.WithPreferences(prefs)
			if prefs.HighContrast {
				a.colors.SidebarLine = a.theme.Border
			}
		}
	}
	return a.theme, a.colors
}

// View renders the full application window.
func (a *App) View(c *ui.Context) {
	a.stateMu.Lock()
	a.inView.Store(true)
	defer func() {
		a.inView.Store(false)
		a.stateMu.Unlock()
	}()
	language := domain.NormalizeLanguage(a.Settings.Language)
	a.language.Store(&language)
	a.windowShortcuts(c)
	a.reconcileMonitor()
	a.shell(c)
}
