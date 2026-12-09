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
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
	"netdog/internal/i18n"
	"netdog/internal/store"
	"netdog/internal/terminalencoding"
	"netdog/internal/theme"
	externalTransport "netdog/internal/transport/external"
	serialTransport "netdog/internal/transport/serial"
	sftptransport "netdog/internal/transport/sftp"
	sshTransport "netdog/internal/transport/ssh"
	telnetTransport "netdog/internal/transport/telnet"
)

// Section identifies a primary vault destination.
type Section string

const (
	SectionServices         Section = "services"
	SectionHosts            Section = "hosts"
	SectionKeychain         Section = "keychain"
	SectionSnippets         Section = "snippets"
	SectionPorts            Section = "port-forwarding"
	SectionKnownHosts       Section = "known-hosts"
	SectionHostFingerprints Section = "host-fingerprints"
	SectionVNC              Section = "vnc"
	SectionSettings         Section = "settings"
	SectionDatabase         Section = "database"
	SectionProxmox          Section = "proxmox"
	SectionPersistentSSH    Section = "persistent-ssh"
)

// App is the native shell state. It lives for the lifetime of the window.
type App struct {
	database       databaseWorkspace
	proxmox        proxmoxWorkspace
	Window         *mygo.Window
	mobile         *mobileWorkspace
	remoteDesktops map[string]*remoteDesktop
	recent         recentConnectionState

	Section              Section
	Query                string
	serviceQuery         string
	vncQuery             string
	keyQuery             string
	snippetQuery         string
	portQuery            string
	connectionScroll     map[string]*ui.ScrollState
	editorReturn         editorReturnMotion
	groupMove            groupMoveFeedback
	connectionGroups     domain.ConnectionGroupState
	connectionGroupError error
	connectionGroupEdit  *connectionGroupDialog
	connectionGroupAdmin *connectionGroupManagement
	groupNotice          i18n.Message
	Selected             string
	Hosts                []domain.Host
	Sessions             []domain.Session
	Active               string
	focusedTerminal      string
	splitTrees           map[string]*domain.Pane
	openingPanes         map[string]time.Time
	paneViewport         paneViewport
	paneFontSize         paneFontSize
	paneLimit            *paneLimitNotice
	Dark                 bool
	Settings             domain.Settings
	settingsScroll       ui.ScrollState
	settingsShortcuts    bool
	settingsOutput       bool
	settingsTelemetry    bool
	terminalBackground   terminalBackgroundState
	shortcutEdit         shortcutEditor
	shortcutError        i18n.Message
	shortcutErrorAction  domain.ShortcutAction
	pendingTerminalFocus string
	activeTool           string
	pendingToolFocus     string
	toolPanes            map[string]workspaceTool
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
	tabRename          *tabRenameDialog

	terminalFullNavigation bool

	portMu      sync.Mutex
	portRuns    map[string]*portRuntime
	portTraffic map[string]*portTraffic
	portStatus  map[string]i18n.Message
	portErrors  map[string]string

	confirmCloseID    string
	stateMu           sync.Mutex
	inView            atomic.Bool
	nextSession       atomic.Uint64
	terminals         map[string]desktopTerminal
	sessionConns      map[string]*sshTransport.Conn
	sshSessions       map[string]*sshSession
	hostOSProbes      map[string]*hostOSProbe
	sshClose          *sshCloseDialog
	persistentSSH     persistentSSHWorkspace
	themeDark         bool
	themePlatform     string
	themeGlass        bool
	themeScheme       domain.ColorScheme
	themeCustomAccent string
	themeFontFamily   string
	themePrefs        ui.Preferences
	theme             *ui.Theme
	colors            theme.Palette
	store             *store.Store
	saveErr           error
	notice            i18n.Message
	noticeKind        string
	noticeRevision    uint64
	hostEditor        bool
	hostEditorSection Section
	hostEditorPage    mobilePage
	sshConfigImport   *sshConfigImport
	editingHost       string
	hostDraft         domain.Host
	hostKey           *hostKeyEditor
	hostTestStatus    i18n.Message
	hostTestRevision  uint64
	hostTestFailed    bool
	hostTesting       bool
	keyEditor         bool
	editingKey        string
	keyDraft          domain.SSHKey
	keyErr            string
	keyFileName       string
	keyEncrypted      bool
	keyImporting      bool
	keyEditVersion    uint64
	keyReplacing      bool
	runKeyPassphrases map[string]runKeyPassphrase
	keyUnlockQueue    []*sshUnlockRequest
	keyUnlockClosed   bool
	hostTrustQueue    []*sshHostTrustRequest
	inlineHostTrust   bool
	portEditor        bool
	editingPort       string
	portDraft         domain.PortForward
	portErr           string
	knownHostsPath    string
	hostFingerprints  hostFingerprintPage

	privateKeyView                          *privateKeyView
	privateKeyInactive, privateKeySuspended bool

	sftpOpen          bool
	sftpClient        *sftptransport.Client
	sftpPath          string
	sftpEntries       []sftptransport.Entry
	sftpSelected      string
	sftpPreview       *filemanager.Preview
	sftpPreviewPanel  filePreviewPanel
	sftpPreviewCancel context.CancelFunc
	sftpError         string
	sftpNotice        string
	sftpLoading       bool
	sftpTransferRoute transferRoute
	sftpGeneration    uint64

	transferMu    sync.Mutex
	transfers     []domain.Transfer
	transferQueue transferQueue

	syncMu              sync.Mutex
	syncStatus          i18n.Message
	syncError           string
	syncRevision        uint64
	syncing             bool
	syncStop            chan struct{}
	updateMu            sync.Mutex
	updateStatus        i18n.Message
	updateKind          string
	updateRevision      uint64
	pendingUpdate       *mygo.Update
	monitorOpen         bool
	monitorData         map[string]monitorState
	monitorRuns         map[string]*monitorRun
	monitorSuspended    bool
	monitorWindowHidden bool
	bridge              *bridge

	terminalExtensions      map[string]*terminalExtension
	terminalHighlights      map[string]*terminalHighlight
	terminalEncodings       map[string]*terminalencoding.Selection
	fileManagers            map[string]*fileManagerPane
	terminalMarkdownOptions markdown.Options
}

// New returns an empty shell. Saved data is restored by AttachStore.
func New() *App {
	return &App{
		database:           databaseWorkspace{sessions: make(map[string]*databaseSession)},
		proxmox:            proxmoxWorkspace{sessions: make(map[string]*proxmoxSession)},
		Section:            SectionHosts,
		Settings:           domain.DefaultSettings(),
		windowPlatform:     runtime.GOOS,
		terminals:          make(map[string]desktopTerminal),
		sessionConns:       make(map[string]*sshTransport.Conn),
		sshSessions:        make(map[string]*sshSession),
		hostOSProbes:       make(map[string]*hostOSProbe),
		remoteDesktops:     make(map[string]*remoteDesktop),
		splitTrees:         make(map[string]*domain.Pane),
		openingPanes:       make(map[string]time.Time),
		portRuns:           make(map[string]*portRuntime),
		portTraffic:        make(map[string]*portTraffic),
		portStatus:         make(map[string]i18n.Message),
		portErrors:         make(map[string]string),
		toolPanes:          make(map[string]workspaceTool),
		monitorData:        make(map[string]monitorState),
		monitorRuns:        make(map[string]*monitorRun),
		terminalExtensions: make(map[string]*terminalExtension),
		terminalHighlights: make(map[string]*terminalHighlight),
		terminalEncodings:  make(map[string]*terminalencoding.Selection),
		fileManagers:       make(map[string]*fileManagerPane),
	}
}

// visibleHosts filters the vault by connection list and the current query.
func (a *App) visibleHosts(vncOnly bool) []domain.Host {
	query := a.Query
	if vncOnly {
		query = a.vncQuery
	}
	out := make([]domain.Host, 0, len(a.Hosts))
	for _, host := range a.Hosts {
		if a.mobile != nil && host.Protocol != domain.ProtocolSSH && !host.Protocol.IsRemoteDesktop() {
			continue
		}
		if (host.Protocol == domain.ProtocolVNC) == vncOnly {
			searchable := host
			searchable.Group = a.connectionGroups.Name(hostConnectionRef(host), host.Group)
			if searchable.Matches(query) {
				out = append(out, host)
			}
		}
	}
	return out
}

// OpenHost opens a session for a saved host.
func (a *App) OpenHost(host domain.Host) {
	a.openHost(host, false)
}

func (a *App) openHost(host domain.Host, persistent bool) {
	a.openHostWithTmux(host, persistent, "")
}

func (a *App) openHostWithTmux(host domain.Host, persistent bool, name string) string {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	host = domain.NormalizeHost(host)
	id := a.newSessionID()
	session := domain.Session{
		ID:     id,
		HostID: host.ID,
		Title:  host.Label,
		Status: domain.SessionConnecting,
		Local:  host.Protocol == domain.ProtocolLocal,
	}
	if persistent && host.Protocol == domain.ProtocolSSH {
		if name == "" {
			name = a.newTmuxSessionName()
		}
		session.SSHSessionName = name
	}
	a.addSessionTab(session)
	if !session.Local {
		a.trackRecentConnection(id, hostConnectionRef(host))
	}
	a.startHostSession(id, host)
	a.persist()
	return id
}

func (a *App) addSessionTab(session domain.Session) {
	a.paneLimit = nil
	a.Sessions = append(a.Sessions, domain.NormalizeSession(session))
	a.focusNewPane(session.ID)
	a.monitorOpen = false
	a.showSessionWorkspace()
}

func (a *App) showSessionWorkspace() {
	if a.sftpOpen {
		a.CloseSFTP()
	}
	if a.Section == SectionVNC && a.hostEditor {
		a.CancelHostEditor()
	}
	a.Section = SectionHosts
	if a.mobile != nil {
		a.showMobilePage(mobileSessions)
	}
}

// newSessionID also checks restored tabs, whose IDs predate this process.
func (a *App) newSessionID() string {
	for {
		id := fmt.Sprintf("session-%d", a.nextSession.Add(1))
		if _, exists := a.session(id); !exists && a.toolPanes[id].owner == "" {
			return id
		}
	}
}

func (a *App) startHostSession(id string, host domain.Host) {
	if host.Protocol.IsRemoteDesktop() {
		for i := range a.Sessions {
			if a.Sessions[i].ID == id {
				a.Sessions[i].Desktop = host.Protocol
				break
			}
		}
		a.startDesktopHost(id, host)
		return
	}
	if a.mobile != nil && host.Protocol != domain.ProtocolSSH {
		a.setSessionError(id, a.T("This connection type is unavailable on mobile."))
		return
	}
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
		a.startSSHSession(id, host)
	default:
		a.setSessionError(id, a.T("Unsupported protocol: %s", host.Protocol))
	}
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
	unlock := a.lockStateIfNeeded()
	defer unlock()
	switch direction {
	case domain.PaneLeft, domain.PaneRight, domain.PaneUp, domain.PaneDown:
	default:
		return
	}
	session, ok := a.session(a.paneOwner(id))
	if !ok || !session.IsTerminal() {
		return
	}
	host, found := a.hostForSession(session)
	if !found {
		a.setNotice(notificationWarning, i18n.M("The host for this session no longer exists."))
		return
	}
	rootID := session.RootID
	if rootID == "" {
		rootID = session.ID
	}
	root := a.splitTrees[rootID]
	if root == nil {
		root = &domain.Pane{SessionID: rootID}
	}
	if !a.splitFits(root, id, direction, a.terminalMinimum()) {
		a.rejectPane(rootID, session.ID, "This pane is too small to split.")
		return
	}
	newID := a.newSessionID()
	if !domain.SplitPaneToward(&root, id, newID, direction) {
		return
	}
	a.paneLimit = nil
	a.splitTrees[rootID] = root
	child := domain.NormalizeSession(domain.Session{
		ID: newID, HostID: host.ID, Title: host.Label, RootID: rootID,
		Status: domain.SessionConnecting, Local: host.Protocol == domain.ProtocolLocal,
		Encoding: session.Encoding,
	})
	a.Sessions = append(a.Sessions, child)
	a.focusNewPane(newID)
	if !child.Local {
		a.trackRecentConnection(newID, hostConnectionRef(host))
	}
	a.startHostSession(newID, host)
	_ = a.persist()
}

func (a *App) hostForSession(session domain.Session) (domain.Host, bool) {
	for _, candidate := range a.Hosts {
		if candidate.ID == session.HostID {
			return candidate, true
		}
	}
	if session.Local {
		return domain.Host{ID: session.HostID, Label: session.Title, Protocol: domain.ProtocolLocal}, true
	}
	return domain.Host{}, false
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
		if a.mobile != nil {
			go conn.Close()
			a.setSessionError(id, a.T("This connection type is unavailable on mobile."))
			return
		}
		if a.attachDesktopTerminal(id, conn) {
			a.setSessionStatus(id, domain.SessionConnected)
		}
	})
}

func (a *App) setSessionStatus(id string, status domain.SessionStatus) {
	for i := range a.Sessions {
		if a.Sessions[i].ID == id {
			a.Sessions[i].Status = status
			a.Sessions[i].Error = ""
			a.Sessions[i].ExitCode = nil
			if status == domain.SessionConnected {
				a.recordRecentConnection(id)
			}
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

// CloseSession closes a session and chooses the nearest remaining tab.
func (a *App) CloseSession(id string) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.requestSessionClose(id)
}

func (a *App) requestSessionClose(id string) {
	if !a.confirmDatabaseClose(id) && !a.confirmSSHClose(id, false) {
		a.closeSession(id)
	}
}

func (a *App) closeSession(id string) {
	session, found := a.session(id)
	if !found {
		return
	}
	activeInWorkspace := a.Active == id
	if active, ok := a.session(a.Active); ok && active.RootID == id {
		activeInWorkspace = true
	}
	if session.RootID != "" {
		a.closeTerminalPane(id)
		return
	}
	if root := a.splitTrees[id]; root != nil {
		for _, childID := range domain.PaneSessions(root) {
			if childID != id && a.toolPanes[childID].owner == "" {
				a.releaseSession(childID)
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
	a.releaseSession(id)
	a.Sessions = append(a.Sessions[:index], a.Sessions[index+1:]...)
	if activeInWorkspace {
		a.requestPaneFocus(neighborSessionTab(a.Sessions, index))
		if a.Active == "" && a.Section == SectionHosts {
			switch session.Kind {
			case domain.SessionDatabase:
				a.Section = SectionDatabase
			case domain.SessionProxmox:
				a.Section = SectionProxmox
			}
			if session.Desktop == domain.ProtocolVNC && session.HostID != "" {
				a.Section = SectionVNC
			}
		}
	}
	a.reconcileMonitor()
	_ = a.persist()
}

func neighborSessionTab(sessions []domain.Session, index int) string {
	for _, session := range sessions[index:] {
		if session.RootID == "" {
			return session.ID
		}
	}
	for i := index - 1; i >= 0; i-- {
		if sessions[i].RootID == "" {
			return sessions[i].ID
		}
	}
	return ""
}

func (a *App) releaseSession(id string) {
	delete(a.recent.pending, id)
	delete(a.openingPanes, id)
	delete(a.terminalHighlights, id)
	delete(a.terminalEncodings, id)
	a.disconnectDatabase(id)
	a.disconnectProxmox(id)
	a.disconnectProxmoxConsole(id)
	a.closeRemoteDesktop(id)
	a.closeSSHSession(id)
	if a.mobile != nil {
		a.mobile.close(id)
	}
	if a.pendingTerminalFocus == id {
		a.pendingTerminalFocus = ""
	}
	for paneID, tool := range a.toolPanes {
		if tool.owner == id {
			delete(a.toolPanes, paneID)
			delete(a.openingPanes, paneID)
		}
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

// CloseAll releases every session when the window goes away.
func (a *App) CloseAll() {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	a.keyUnlockClosed = true
	a.closePrivateKeyView()
	clear(a.runKeyPassphrases)
	for _, request := range a.keyUnlockQueue {
		request.cancel()
	}
	a.keyUnlockQueue = nil
	for _, request := range a.hostTrustQueue {
		request.cancel()
	}
	a.hostTrustQueue = nil
	a.CancelKeyEditor()
	a.closeHostEditor()
	a.stopMonitor("")
	a.CloseSFTP()
	a.stopTransfers()
	a.StopAllPortForwards()
	a.StopAutoSync()
	a.StopBridge()
	for id := range a.database.sessions {
		a.disconnectDatabase(id)
	}
	for id := range a.proxmox.sessions {
		a.disconnectProxmox(id)
	}
	for id := range a.proxmox.consoles {
		a.disconnectProxmoxConsole(id)
	}
	for id := range a.remoteDesktops {
		a.closeRemoteDesktop(id)
	}
	a.proxmox.draft, a.proxmox.picking = nil, false
	a.stopPersistentSSH()
	if a.sshClose != nil {
		if a.sshClose.cancel != nil {
			a.sshClose.cancel()
		}
		a.sshClose = nil
	}
	for id := range a.sshSessions {
		a.closeSSHSession(id)
	}
	for _, probe := range a.hostOSProbes {
		probe.cancel()
	}
	clear(a.hostOSProbes)
	a.database.pickerVersion++
	a.database.picking = false
	for id := range a.fileManagers {
		a.closeFileManager(id)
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
	clear(a.terminalHighlights)
	clear(a.terminalEncodings)
	if a.mobile != nil {
		if a.mobile.glass != nil {
			a.mobile.glass.close()
			a.mobile.glass = nil
		}
		for id := range a.mobile.terminals {
			a.mobile.close(id)
			delete(a.sessionConns, id)
		}
	}
	a.Sessions = nil
	clear(a.recent.pending)
	a.Active = ""
	a.focusedTerminal = ""
	a.pendingTerminalFocus = ""
	a.activeTool = ""
	a.pendingToolFocus = ""
	clear(a.toolPanes)
	clear(a.openingPanes)
	a.splitTrees = make(map[string]*domain.Pane)
	a.monitorData = make(map[string]monitorState)
}

// BeginNewHost opens an empty host editor.
func (a *App) BeginNewHost() {
	a.openHostEditor(domain.Host{Protocol: domain.ProtocolSSH, Port: 22})
}

func (a *App) beginNewVNC() {
	a.openHostEditor(domain.Host{Protocol: domain.ProtocolVNC, Port: domain.ProtocolVNC.DesktopPort()})
}

// EditHost opens the editor for a saved host.
func (a *App) EditHost(id string) {
	for _, host := range a.Hosts {
		if host.ID == id {
			a.openHostEditor(host)
			return
		}
	}
}

func (a *App) openHostEditor(draft domain.Host) {
	a.hostEditorSection = a.Section
	if a.mobile != nil {
		a.hostEditorPage = a.mobile.page
	}
	a.Section = SectionHosts
	if draft.Protocol == domain.ProtocolVNC {
		a.Section = SectionVNC
	} else if a.mobile != nil {
		a.showMobilePage(mobileHosts)
	}
	a.hostDraft = draft
	a.editingHost = draft.ID
	a.Selected = draft.ID
	a.hostEditor = true
	a.hostKey = &hostKeyEditor{original: draft, preserveClearedKey: true}
	a.hostDraft.PrivateKey, a.hostDraft.Passphrase = "", ""
	a.hostTestStatus = i18n.Message{}
	a.hostTestFailed = false
	a.hostTesting = false
}

// CancelHostEditor discards the current draft and returns to its source page.
func (a *App) CancelHostEditor() {
	if a.hostEditor {
		a.returnFromHostEditor(a.editingHost)
	}
	a.closeHostEditor()
}

func (a *App) returnFromHostEditor(id string) {
	a.Section = a.hostEditorSection
	if a.mobile != nil {
		a.mobile.page = a.hostEditorPage
	}
	a.revealEditedConnection(id)
}

func (a *App) closeHostEditor() {
	if a.mobile != nil {
		a.mobile.deleteHost = ""
	}
	a.hostEditor = false
	a.editingHost = ""
	a.hostDraft = domain.Host{}
	a.hostKey = nil
	a.hostTestStatus = i18n.Message{}
	a.hostTestFailed = false
	a.hostTesting = false
}

// SaveHostEditor validates and persists the host draft.
func (a *App) SaveHostEditor() error {
	if a.hostDraft.Hostname == "" {
		return fmt.Errorf("hostname is required")
	}
	host := domain.NormalizeHost(a.hostDraftWithSavedKey())
	if host.Protocol.IsRemoteDesktop() {
		if err := host.ValidateRemoteDesktop(); err != nil {
			return err
		}
	}
	if _, err := domain.CompileTerminalLogRules(host.TerminalLogRules); err != nil {
		return err
	}
	// Older imports may contain opaque credentials. Keep an unchanged
	// private key editable while requiring new key material to be usable.
	runPassphrase := ""
	keyChanged := !a.hostKeyUnchanged(host)
	if keyChanged {
		if err := a.validateHostKey(&host); err != nil {
			return err
		}
		if host.PrivateKey != "" && host.KeyEncryption == domain.KeyEncrypted {
			host.PassphraseMode = domain.EffectivePassphraseMode(host.PassphraseMode, "")
			if host.PassphraseMode == domain.PassphraseThisRun {
				runPassphrase = host.Passphrase
			}
			if host.PassphraseMode != domain.PassphraseRemember {
				host.Passphrase = ""
			}
		}
		if err := a.sealKeyPair(&host.PrivateKey, &host.Passphrase); err != nil {
			return err
		}
	}
	if host.ID == "" {
		host.ID = fmt.Sprintf("host-%d-%d", time.Now().UnixMilli(), a.nextSession.Add(1))
	}
	if err := a.validateHostRoute(host); err != nil {
		return err
	}
	previous, selection, section := a.Hosts, a.Selected, a.Section
	hosts := append([]domain.Host(nil), previous...)
	if a.editingHost == "" {
		hosts = append(hosts, host)
	} else {
		found := false
		for i := range hosts {
			if hosts[i].ID == a.editingHost {
				previousHost := hosts[i]
				host.DetectedOS = previousHost.DetectedOS
				hosts[i] = host
				if !sameHostOSEndpoint(domain.NormalizeHost(previousHost), host) {
					invalidateHostOSRoutes(host.ID, hosts)
				}
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("host no longer exists")
		}
	}
	a.Hosts, a.Selected = hosts, host.ID
	if a.hostEditor {
		a.Section = a.hostEditorSection
	} else if host.Protocol == domain.ProtocolVNC {
		a.Section = SectionVNC
	}
	if err := a.persist(); err != nil {
		a.Hosts, a.Selected, a.Section = previous, selection, section
		return err
	}
	if keyChanged {
		a.rememberKeyForRun("host:"+host.ID, host.PrivateKey, runPassphrase)
	}
	a.configureTerminalHighlights()
	if a.hostEditor {
		a.returnFromHostEditor(host.ID)
	}
	a.closeHostEditor()
	return nil
}

// TestHostDraft checks the host editor credentials without opening a terminal.
func (a *App) TestHostDraft() {
	a.hostTestRevision++
	draft := a.hostDraft
	host := domain.NormalizeHost(a.hostDraftWithSavedKey())
	if err := a.validateHostKey(&host); err != nil {
		a.hostTestStatus = i18n.M(err.Error())
		a.hostTestFailed = true
		return
	}
	var route []domain.Host
	if host.Protocol.IsRemoteDesktop() {
		if err := host.ValidateRemoteDesktop(); err != nil {
			a.hostTestStatus, a.hostTestFailed = i18n.M(err.Error()), true
			return
		}
	}
	if host.Protocol == domain.ProtocolSSH || host.JumpHostID != "" {
		var err error
		if host.Protocol == domain.ProtocolVNC {
			route, err = domain.SSHJumpRoute(host.JumpHostID, a.Hosts)
			for i := range route {
				route[i] = a.authorizeSSHHost(route[i], false)
			}
		} else {
			route, err = a.sshRouteFor(host, true)
		}
		if err != nil {
			a.hostTestStatus = i18n.M(err.Error())
			a.hostTestFailed = true
			return
		}
	}
	knownHosts, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	editor := a.hostKey
	a.hostTesting = true
	a.hostTestStatus = i18n.M("Connecting...")
	a.hostTestFailed = false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		status, err := a.testHostConnection(ctx, host, knownHosts, verify, route...)
		a.update(func() {
			if a.hostKey != editor {
				return
			}
			a.hostTesting = false
			current := a.hostDraft
			if !sameHostKey(current, draft) || current.Password != draft.Password ||
				current.Protocol != draft.Protocol || current.Hostname != draft.Hostname ||
				current.Port != draft.Port || current.JumpHostID != draft.JumpHostID ||
				current.Username != draft.Username || current.RDPDomain != draft.RDPDomain ||
				current.RDPCertificate != draft.RDPCertificate {
				a.hostTestStatus = i18n.Message{}
				return
			}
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
	case domain.ProtocolVNC, domain.ProtocolRDP:
		return a.testDesktopHost(ctx, host, knownHosts, verify, route)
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

// DeleteHost removes a saved host.
func (a *App) DeleteHost(id string) {
	for _, host := range a.Hosts {
		if host.JumpHostID == id && id != "" {
			a.setNotice(notificationWarning, i18n.M("This host is used as a jump host. Update dependent hosts before deleting it."))
			return
		}
	}
	for i := range a.Hosts {
		if a.Hosts[i].ID != id {
			continue
		}
		a.Hosts = append(a.Hosts[:i], a.Hosts[i+1:]...)
		a.rememberKeyForRun("host:"+id, "", "")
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
			previous := a.Keys
			a.Keys = append(append([]domain.SSHKey(nil), a.Keys[:i]...), a.Keys[i+1:]...)
			if err := a.persist(); err != nil {
				a.Keys = previous
				return
			}
			a.rememberKeyForRun("key:"+id, "", "")
			if a.editingKey == id {
				a.CancelKeyEditor()
			}
			return
		}
	}
}

// BeginNewKey opens an empty identity editor.
func (a *App) BeginNewKey() {
	a.keyEditVersion++
	a.keyFileName, a.keyEncrypted, a.keyImporting = "", false, false
	a.keyDraft = domain.SSHKey{Label: a.T("New key"), PassphraseMode: domain.PassphraseAlwaysAsk}
	a.keyReplacing = false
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
			a.keyDraft.PrivateKey, a.keyDraft.Passphrase = "", ""
			a.keyDraft.PassphraseMode = domain.EffectivePassphraseMode(key.PassphraseMode, key.Passphrase)
			a.keyReplacing = false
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
	a.keyReplacing = false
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
	existing, found := a.savedKey(a.editingKey)
	replacing := !found || a.keyReplacing || key.PrivateKey != "" || key.PublicKey != existing.PublicKey
	previousMode := domain.EffectivePassphraseMode(existing.PassphraseMode, existing.Passphrase)
	modeChanged := key.PassphraseMode != previousMode
	entered := key.Passphrase
	if replacing {
		if a.keyReplacing && key.PrivateKey == "" {
			return domain.ErrInvalidSSHPrivateKey
		}
		var err error
		key, err = domain.PrepareSSHKey(key)
		if err != nil {
			return err
		}
	} else {
		key.PrivateKey = existing.PrivateKey
		key.Encryption = existing.Encryption
		if key.Encryption == domain.KeyEncrypted && (entered != "" || modeChanged && key.PassphraseMode == domain.PassphraseRemember) {
			private, err := a.openKeySecret(key.PrivateKey)
			if err != nil {
				return err
			}
			if _, _, err := domain.ParseSSHPrivateKey(private, entered); err != nil {
				return err
			}
		} else if !modeChanged {
			key.Passphrase = existing.Passphrase
			key.PassphraseMode = existing.PassphraseMode
		}
	}
	runPassphrase := ""
	if key.Encryption == domain.KeyEncrypted && (replacing || modeChanged || entered != "") {
		key.PassphraseMode = domain.EffectivePassphraseMode(key.PassphraseMode, "")
		if key.PassphraseMode == domain.PassphraseThisRun {
			runPassphrase = entered
		}
		if key.PassphraseMode != domain.PassphraseRemember {
			key.Passphrase = ""
		}
	}
	if err := a.sealKeyPair(&key.PrivateKey, &key.Passphrase); err != nil {
		return err
	}

	if key.ID == "" {
		key.ID = fmt.Sprintf("key-%d-%d", time.Now().UnixMilli(), a.nextSession.Add(1))
	}
	previous := a.Keys
	previousHosts := a.Hosts
	if found && (replacing || modeChanged || entered != "") {
		a.Hosts = append([]domain.Host(nil), a.Hosts...)
		for i := range a.Hosts {
			if a.Hosts[i].IdentityFileID == key.ID && a.Hosts[i].PrivateKey == "" {
				a.Hosts[i].Passphrase = ""
			}
		}
	}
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
			a.Keys, a.Hosts = previous, previousHosts
			return fmt.Errorf("identity no longer exists")
		}
	}
	if err := a.persist(); err != nil {
		a.Keys, a.Hosts = previous, previousHosts
		return err
	}
	if replacing || modeChanged || entered != "" {
		a.rememberKeyForRun("key:"+key.ID, key.PrivateKey, runPassphrase)
	}
	a.CancelKeyEditor()
	return nil
}

func (a *App) savedKey(id string) (domain.SSHKey, bool) {
	for _, key := range a.Keys {
		if key.ID == id && id != "" {
			return key, true
		}
	}
	return domain.SSHKey{}, false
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
	a.portMu.Lock()
	delete(a.portTraffic, id)
	delete(a.portStatus, id)
	a.portMu.Unlock()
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
		if hasSSHService(host) {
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
	if a.portEditor {
		a.revealEditedConnection(a.editingPort)
	}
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
				old := a.Ports[i]
				if old.HostID != forward.HostID || old.ListenAddress() != forward.ListenAddress() || old.DestinationAddress() != forward.DestinationAddress() {
					a.StopPortForward(old.ID)
					a.portMu.Lock()
					delete(a.portTraffic, old.ID)
					a.portMu.Unlock()
				}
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
	err := a.persist()
	if err == nil {
		a.revealEditedConnection(forward.ID)
	}
	return err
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
	generation := a.sftpGeneration
	transfer := a.transferRoute(route)
	a.sftpTransferRoute = transfer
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
				if a.sftpGeneration != generation {
					return
				}
				a.sftpLoading = false
				a.sftpError = err.Error()
			})
			return
		}
		home, err := client.Home()
		if err != nil {
			client.Close()
			a.update(func() {
				if a.sftpGeneration != generation {
					return
				}
				a.sftpLoading = false
				a.sftpError = err.Error()
			})
			return
		}
		a.update(func() {
			if generation != a.sftpGeneration {
				_ = client.Close()
				return
			}
			a.sftpClient = client
			a.rememberRecentConnection(hostConnectionRef(host))
			a.loadSFTP(home)
			a.activateTransfers(transfer)
		})
	}()
}

// CloseSFTP closes the file browser and its transport.
func (a *App) CloseSFTP() {
	a.sftpGeneration++
	a.clearSFTPPreview()
	a.sftpTransferRoute = transferRoute{}
	if a.sftpClient != nil {
		_ = a.sftpClient.Close()
	}
	a.sftpOpen = false
	a.sftpClient = nil
	a.sftpPath = ""
	a.sftpEntries = nil
	a.sftpSelected = ""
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
	if a.sftpClient == nil || a.sftpLoading {
		return
	}
	if entry.Dir {
		a.loadSFTP(entry.Path)
		return
	}
	a.sftpSelected = entry.Path
	a.sftpError = ""
	a.loadSFTPFilePreview(false)
}

func (a *App) loadSFTP(dir string) {
	if a.sftpClient == nil {
		return
	}
	a.clearSFTPPreview()
	a.sftpSelected = ""
	a.sftpLoading = true
	a.sftpGeneration++
	generation := a.sftpGeneration
	client := a.sftpClient
	go func() {
		entries, err := client.List(dir)
		a.update(func() {
			if a.sftpGeneration != generation {
				return
			}
			a.sftpLoading = false
			if err != nil {
				a.sftpError = err.Error()
				return
			}
			a.sftpPath = dir
			a.sftpEntries = entries
			a.sftpError = ""
			a.sftpNotice = ""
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
	dir, route := a.sftpPath, a.sftpTransferRoute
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
		if err := a.queueUploads(context.Background(), route, paths, dir, false); err != nil {
			a.setSFTPError(err)
		}
	}()
}

// SFTPUploadFolder asks for a local folder and queues it recursively.
func (a *App) SFTPUploadFolder() {
	if a.sftpClient == nil || a.sftpPath == "" {
		return
	}
	dir, route := a.sftpPath, a.sftpTransferRoute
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
		if err := a.queueUploads(context.Background(), route, paths, dir, false); err != nil {
			a.setSFTPError(err)
		}
	}()
}

// downloadSFTP asks for a destination and queues the entry.
func (a *App) downloadSFTP(remote string, directory bool) {
	if a.sftpClient == nil || remote == "" {
		return
	}
	client, route := a.sftpClient, a.sftpTransferRoute
	go func() {
		if directory {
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
				if err := a.queueRemoteDownloads(context.Background(), route, filemanager.Remote(client), []string{remote}, target[0], false); err != nil {
					a.setSFTPError(err)
				}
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
			if err := a.queueTransferTasks(route, []domain.Transfer{{Direction: domain.TransferDownload, LocalPath: target, RemotePath: remote}}); err != nil {
				a.setSFTPError(err)
			}
		}
	}()
}

func (a *App) setSFTPError(err error) {
	a.update(func() {
		a.sftpLoading = false
		a.sftpError = err.Error()
	})
}

// SelectSession changes the active tab.
func (a *App) SelectSession(id string) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	session, ok := a.session(a.paneOwner(id))
	if !ok {
		return
	}
	if a.workspaceRoot(id) != a.workspaceRoot(a.Active) {
		a.paneLimit = nil
	}
	a.requestPaneFocus(id)
	if !session.IsTerminal() {
		a.monitorOpen = false
	}
	a.showSessionWorkspace()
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
	state, found, err := s.LoadForApp()
	if err != nil {
		return err
	}
	// A failed load or migration must not enable later writes from the empty
	// startup state, which could overwrite the user's original vault.
	a.store = s
	a.loadTerminalBackgrounds(s)
	a.loadTransferTasks(s)
	a.connectionGroups, a.connectionGroupError = s.LoadConnectionGroups()
	a.recent.history, a.recent.loadError = s.LoadRecentConnections()
	a.recent.saveFailed = false
	// Always open the services directory. Restored sessions remain in their tabs.
	a.Section = SectionServices
	if found {
		a.Selected = state.Selected
		a.Hosts = state.Hosts
		a.Settings = state.Settings
		a.persistentSSH.records = state.PersistentSSH
		a.ApplyLanguage()
		a.Keys = state.Keys
		a.Snippets = state.Snippets
		a.Known = state.Known
		a.Ports = state.Ports
		a.restorePersistentSSHRecords(state.OpenTabs)
		if a.mobile == nil && state.Settings.RestoreSessions && len(state.OpenTabs) > 0 {
			for _, session := range state.OpenTabs {
				if session.Restorable() {
					session.Encoding = session.Encoding.Normalized()
					a.Sessions = append(a.Sessions, session)
				}
			}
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
			if len(a.Sessions) != 0 {
				a.Active = a.Sessions[0].ID
			}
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
	if a.mobile == nil {
		a.StartAutoSync()
	}
	if err := a.persist(); err != nil {
		return err
	}
	if len(a.Sessions) > 0 {
		for i, session := range a.Sessions {
			found := false
			for _, host := range a.Hosts {
				if host.ID == session.HostID {
					a.Sessions[i].Local = host.Protocol == domain.ProtocolLocal
					a.Sessions[i].Desktop = ""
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

// SaveError returns the most recent persistence failure.
func (a *App) SaveError() error {
	return a.saveErr
}

// ReportProfileError informs the user that the local profile could not be opened.
func (a *App) ReportProfileError() {
	a.setNotice(notificationError, i18n.M("Could not open the local profile. Changes will not be saved."))
	a.refresh()
}

func (a *App) ReportSessionOnlyVault() {
	a.setNotice(notificationWarning, i18n.M("The vault is unavailable. Changes apply to this run only."))
}

// Import replaces the host list from a compatible vault export file.
func (a *App) Import(path string) (int, error) {
	if a.store == nil {
		return 0, fmt.Errorf("native state is not attached")
	}
	count, err := a.store.ImportVault(path)
	if err != nil {
		return 0, err
	}
	state, _, err := a.store.LoadForApp()
	if err != nil {
		return 0, err
	}
	a.Section = SectionHosts
	a.Selected = ""
	for _, host := range a.Hosts {
		a.rememberKeyForRun("host:"+host.ID, "", "")
	}
	a.Hosts = state.Hosts
	return count, nil
}

func (a *App) persist() error {
	if a.store == nil {
		return nil
	}
	var tabs []domain.Session
	for _, session := range a.Sessions {
		if session.Restorable() {
			tabs = append(tabs, session)
		}
	}
	section := a.Section
	if section == SectionHostFingerprints {
		section = SectionKnownHosts
	}
	err := a.store.Save(store.State{
		Section:       string(section),
		Selected:      a.Selected,
		Hosts:         a.Hosts,
		Settings:      a.Settings,
		Keys:          a.Keys,
		Snippets:      a.Snippets,
		Known:         a.Known,
		Ports:         a.Ports,
		OpenTabs:      tabs,
		Layouts:       a.terminalLayouts(),
		PersistentSSH: a.persistentSSH.records,
	})
	a.saveErr = err
	return err
}

func (a *App) appearance(dark bool) (*ui.Theme, theme.Palette) {
	return a.appearanceWithPreferences(dark, ui.Preferences{})
}

func (a *App) appearanceWithPreferences(dark bool, prefs ui.Preferences) (*ui.Theme, theme.Palette) {
	glass := a.glassAppearance()
	scheme := domain.NormalizeColorScheme(a.Settings.ColorScheme)
	accent := ""
	if scheme == domain.ColorSchemeCustom {
		accent = domain.NormalizeCustomAccent(a.Settings.CustomAccent)
		if accent == "" {
			scheme = domain.ColorSchemeDefault
		}
	}
	family := interfaceFontFamily(a.Settings.InterfaceFont)
	followPreferences := glass || a.mobile != nil && a.mobile.apple || scheme != domain.ColorSchemeDefault
	if !followPreferences {
		prefs = ui.Preferences{}
	}
	if scheme != domain.ColorSchemeDefault {
		prefs.Accent = ui.Transparent
	}
	if a.theme == nil || a.themeDark != dark || a.themePlatform != a.windowPlatform ||
		a.themeGlass != glass || a.themeScheme != scheme || a.themeCustomAccent != accent ||
		a.themeFontFamily != family || a.themePrefs != prefs {
		a.themeDark = dark
		a.themePlatform = a.windowPlatform
		a.themeGlass = glass
		a.themeScheme = scheme
		a.themeCustomAccent = accent
		a.themeFontFamily = family
		a.themePrefs = prefs
		a.theme, a.colors = schemeAppearance(scheme, accent, dark, glass)
		a.theme.Font = family
		if followPreferences {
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
	a.proxmox.visibleID = ""
	a.inlineHostTrust = false
	defer func() {
		a.reconcileProxmoxRefresh()
		a.inView.Store(false)
		a.stateMu.Unlock()
	}()
	language := domain.NormalizeLanguage(a.Settings.Language)
	a.language.Store(&language)
	a.releaseInactiveDesktopInput()
	colors := a.viewAppearance(c)
	var bottomNavigationHeight float32
	if a.mobile != nil {
		bottomNavigationHeight = a.mobileView(c, colors)
	} else {
		a.windowShortcuts(c)
		a.reconcileMonitor()
		a.shell(c, colors)
	}
	a.notificationView(c, bottomNavigationHeight)
	a.tabRenameView(c)
	a.databaseCloseView(c)
	a.sshConfigImportView(c)
	a.sshCloseView(c)
	a.connectionGroupDialogView(c)
	a.connectionGroupManagementView(c)
	a.persistentTaskDialog(c)
	if !a.hostTrustView(c) {
		a.keyUnlockView(c)
	}
	a.privateKeyDialog(c)
	a.reconcilePersistentSSH()
}
