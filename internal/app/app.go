package app

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
	"netcatty/internal/theme"
	sftptransport "netcatty/internal/transport/sftp"
	sshTransport "netcatty/internal/transport/ssh"
)

// Section identifies a primary vault destination.
type Section string

const (
	SectionHosts      Section = "hosts"
	SectionKeychain   Section = "keychain"
	SectionSnippets   Section = "snippets"
	SectionPorts      Section = "port-forwarding"
	SectionKnownHosts Section = "known-hosts"
	SectionSettings   Section = "settings"
)

// App is the native shell state. It lives for the lifetime of the window.
type App struct {
	Window *mygo.Window

	Section  Section
	Query    string
	Selected string
	Hosts    []domain.Host
	Sessions []domain.Session
	Active   string
	Dark     bool
	Settings domain.Settings
	Keys     []domain.SSHKey
	Snippets []domain.Snippet
	Known    []domain.KnownHost
	Ports    []domain.PortForward

	portMu     sync.Mutex
	portRuns   map[string]*portRuntime
	portStatus map[string]string
	portErrors map[string]string

	confirmCloseID string
	nextSession    atomic.Uint64
	terminals      map[string]*terminal.Terminal
	themeDark      bool
	theme          *ui.Theme
	colors         theme.Palette
	store          *store.Store
	saveErr        error
	hostEditor     bool
	editingHost    string
	hostDraft      domain.Host
	hostTestStatus string
	hostTesting    bool
	keyEditor      bool
	editingKey     string
	keyDraft       domain.SSHKey
	keyErr         string
	portEditor     bool
	editingPort    string
	portDraft      domain.PortForward
	portErr        string
	knownHostsPath string
	sftpOpen       bool
	sftpClient     *sftptransport.Client
	sftpPath       string
	sftpEntries    []sftptransport.Entry
	sftpSelected   string
	sftpPreview    string
	sftpError      string
	sftpNotice     string
	sftpLoading    bool
}

// New returns a shell seeded with representative vault data.
func New() *App {
	return &App{
		Section:  SectionHosts,
		Settings: domain.DefaultSettings(),
		Keys: []domain.SSHKey{
			{ID: "key-deploy", Label: "Deploy key", PublicKey: "ssh-ed25519 ... deploy@netcatty"},
		},
		Snippets: []domain.Snippet{
			{ID: "snippet-uptime", Label: "Check uptime", Command: "uptime"},
			{ID: "snippet-disk", Label: "Disk usage", Command: "df -h"},
		},
		Known: []domain.KnownHost{
			{ID: "known-edge", Hostname: "edge-01.example.net", Port: 22, KeyType: "ssh-ed25519"},
		},
		Ports: []domain.PortForward{
			{ID: "port-db", Label: "Database", HostID: "db-1", LocalPort: 5432, RemoteHost: "127.0.0.1", RemotePort: 5432},
		},
		Hosts: []domain.Host{
			domain.NormalizeHost(domain.Host{ID: "edge-1", Label: "Edge Gateway", Hostname: "edge-01.example.net", Username: "ops", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "build-1", Label: "Build Runner", Hostname: "build-02.example.net", Username: "deploy", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "db-1", Label: "Primary Database", Hostname: "db-01.example.net", Username: "dba", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "lab-1", Label: "Home Lab", Hostname: "192.168.1.20", Username: "admin", Group: "Lab", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "local", Label: "Local Terminal", Hostname: "localhost", Username: "local", Group: "Local", Protocol: domain.ProtocolLocal}),
		},
		terminals:  make(map[string]*terminal.Terminal),
		portRuns:   make(map[string]*portRuntime),
		portStatus: make(map[string]string),
		portErrors: make(map[string]string),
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
	host = a.resolveHostCredentials(host)
	id := fmt.Sprintf("session-%d", a.nextSession.Add(1))
	session := domain.NormalizeSession(domain.Session{
		ID:     id,
		HostID: host.ID,
		Title:  host.Label,
		Status: domain.SessionConnecting,
		Local:  host.Protocol == domain.ProtocolLocal,
	})
	a.Sessions = append(a.Sessions, session)
	a.Active = id

	if host.Protocol != domain.ProtocolLocal {
		go a.openRemoteSession(id, host)
		a.persist()
		return
	}
	a.createLocalTerminal(id)
	a.persist()
}

func (a *App) createLocalTerminal(id string) {
	options := a.terminalOptions()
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
		a.Sessions[len(a.Sessions)-1].Status = domain.SessionClosed
		return
	}
	a.Sessions[len(a.Sessions)-1].Status = domain.SessionConnected
	a.terminals[id] = term
}

func (a *App) openRemoteSession(id string, host domain.Host) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := sshTransport.DialWithApproval(ctx, host, a.knownHostsPath, a.Settings.VerifyHostKeys, a.approveHostKey)
	if err != nil {
		a.update(func() {
			a.setSessionError(id, err.Error())
		})
		return
	}
	a.update(func() {
		options := a.terminalOptions()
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
		a.setSessionStatus(id, domain.SessionConnected)
	})
}

func (a *App) terminalOptions() terminal.Options {
	theme := terminal.LightTheme()
	if a.Dark {
		theme = terminal.DarkTheme()
	}
	return terminal.Options{
		Theme:      theme,
		DarkTheme:  terminal.DarkTheme(),
		Font:       terminal.Font{Size: a.Settings.TerminalFontSize},
		Scrollback: a.Settings.ScrollbackLines * 200,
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
	a.OpenHost(domain.NormalizeHost(domain.Host{ID: "local", Label: "Local Terminal", Protocol: domain.ProtocolLocal}))
}

// CloseSession closes a native terminal and chooses the nearest remaining tab.
func (a *App) CloseSession(id string) {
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
	if term := a.terminals[id]; term != nil {
		term.Close()
		delete(a.terminals, id)
	}
	a.Sessions = append(a.Sessions[:index], a.Sessions[index+1:]...)
	if a.Active == id {
		switch {
		case len(a.Sessions) == 0:
			a.Active = ""
		case index >= len(a.Sessions):
			a.Active = a.Sessions[len(a.Sessions)-1].ID
		default:
			a.Active = a.Sessions[index].ID
		}
	}
}

// CloseAll releases every terminal when the window goes away.
func (a *App) CloseAll() {
	a.CloseSFTP()
	a.StopAllPortForwards()
	for id, term := range a.terminals {
		term.Close()
		delete(a.terminals, id)
	}
	a.Sessions = nil
	a.Active = ""
}

// BeginNewHost opens an empty host editor.
func (a *App) BeginNewHost() {
	a.hostDraft = domain.Host{Protocol: domain.ProtocolSSH, Port: 22}
	a.editingHost = ""
	a.hostEditor = true
	a.hostTestStatus = ""
	a.Selected = ""
}

// EditHost opens the editor for a saved host.
func (a *App) EditHost(id string) {
	for _, host := range a.Hosts {
		if host.ID != id {
			continue
		}
		a.hostDraft = host
		a.editingHost = id
		a.hostEditor = true
		a.hostTestStatus = ""
		a.Selected = id
		return
	}
}

// CancelHostEditor discards the current draft.
func (a *App) CancelHostEditor() {
	a.hostEditor = false
	a.editingHost = ""
	a.hostDraft = domain.Host{}
	a.hostTestStatus = ""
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
	a.hostTestStatus = ""
	return a.persist()
}

// TestHostDraft checks the host editor credentials without opening a terminal.
func (a *App) TestHostDraft() {
	host := a.resolveHostCredentials(domain.NormalizeHost(a.hostDraft))
	a.hostTesting = true
	a.hostTestStatus = "Connecting..."
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client, err := sshTransport.DialClientWithApproval(ctx, host, a.knownHostsPath, a.Settings.VerifyHostKeys, a.approveHostKey)
		if err == nil {
			_ = client.Close()
		}
		a.update(func() {
			a.hostTesting = false
			if err != nil {
				a.hostTestStatus = err.Error()
				return
			}
			a.hostTestStatus = fmt.Sprintf("Connected to %s as %s", host.Address(), host.Username)
		})
	}()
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
	a.keyDraft = domain.SSHKey{Label: "New key"}
	a.editingKey = ""
	a.keyErr = ""
	a.keyEditor = true
}

// EditKey opens an identity editor.
func (a *App) EditKey(id string) {
	for _, key := range a.Keys {
		if key.ID == id {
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
	if key.ID == "" {
		key.ID = fmt.Sprintf("key-%d", time.Now().UnixMilli())
	}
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
			return fmt.Errorf("identity no longer exists")
		}
	}
	a.CancelKeyEditor()
	return a.persist()
}

// AddSnippet adds an empty reusable command.
func (a *App) AddSnippet() {
	id := fmt.Sprintf("snippet-%d", time.Now().UnixMilli())
	a.Snippets = append(a.Snippets, domain.Snippet{ID: id, Label: "New snippet", Command: "echo hello"})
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
	a.portDraft = domain.PortForward{Label: "New forward", LocalPort: 8080, RemoteHost: "127.0.0.1", RemotePort: 80}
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
	if !found || host.Protocol == domain.ProtocolLocal {
		return
	}
	host = a.resolveHostCredentials(host)
	a.CloseSFTP()
	a.sftpOpen = true
	a.sftpLoading = true
	a.sftpError = ""
	a.sftpPreview = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client, err := sftptransport.DialWithApproval(ctx, host, a.knownHostsPath, a.Settings.VerifyHostKeys, a.approveHostKey)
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
		})
	}()
}

// CloseSFTP closes the file browser and its transport.
func (a *App) CloseSFTP() {
	if a.sftpClient != nil {
		_ = a.sftpClient.Close()
	}
	a.sftpOpen = false
	a.sftpClient = nil
	a.sftpPath = ""
	a.sftpEntries = nil
	a.sftpSelected = ""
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
		a.loadSFTP(entry.Path)
		return
	}
	data, err := a.sftpClient.Read(entry.Path, 1<<20)
	if err != nil {
		a.sftpError = err.Error()
		return
	}
	a.sftpSelected = entry.Path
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

// SFTPUpload asks for a local file and copies it into the current directory.
func (a *App) SFTPUpload() {
	if a.sftpClient == nil || a.sftpPath == "" {
		return
	}
	dir := a.sftpPath
	client := a.sftpClient
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.Window,
			Title:  "Upload to " + dir,
		})
		if err != nil {
			a.setSFTPError(err)
			return
		}
		if len(paths) == 0 {
			return
		}
		local := paths[0]
		data, err := os.ReadFile(local)
		if err != nil {
			a.setSFTPError(err)
			return
		}
		remote := path.Join(dir, filepath.Base(local))
		if client.Exists(remote) {
			result, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  a.Window,
				Type:    mygo.MessageQuestion,
				Title:   "Replace remote file?",
				Message: remote + " already exists.",
				Buttons: []string{"Replace", "Cancel"},
			})
			if dialogErr != nil {
				a.setSFTPError(dialogErr)
				return
			}
			if result.Button != 0 {
				return
			}
		}
		a.update(func() { a.sftpLoading = true })
		if err := client.Write(remote, data); err != nil {
			a.setSFTPError(err)
			return
		}
		a.update(func() {
			a.sftpLoading = false
			a.sftpNotice = fmt.Sprintf("Uploaded %s", filepath.Base(local))
		})
		a.loadSFTP(dir)
	}()
}

// SFTPDownload asks for a local destination and saves the selected file.
func (a *App) SFTPDownload() {
	if a.sftpClient == nil || a.sftpSelected == "" {
		return
	}
	remote := a.sftpSelected
	client := a.sftpClient
	go func() {
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      a.Window,
			Title:       "Download " + path.Base(remote),
			DefaultPath: path.Base(remote),
		})
		if err != nil {
			a.setSFTPError(err)
			return
		}
		if target == "" {
			return
		}
		a.update(func() { a.sftpLoading = true })
		data, err := client.Read(remote, 64<<20)
		if err != nil {
			a.setSFTPError(err)
			return
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			a.setSFTPError(err)
			return
		}
		a.update(func() {
			a.sftpLoading = false
			a.sftpNotice = fmt.Sprintf("Downloaded %s", path.Base(remote))
		})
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
	a.Active = id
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
	mygo.RunOnMain(func() {
		fn()
		if a.Window != nil {
			a.Window.Invalidate()
		}
	})
}

// AttachStore restores persisted state and enables saving.
func (a *App) AttachStore(s *store.Store) error {
	a.store = s
	state, found, err := s.Load()
	if err != nil {
		return err
	}
	if found {
		a.Section = parseSection(state.Section)
		a.Selected = state.Selected
		a.Hosts = state.Hosts
		a.Settings = state.Settings
		a.Keys = state.Keys
		a.Snippets = state.Snippets
		a.Known = state.Known
		a.Ports = state.Ports
	}
	return a.persist()
}

// SetKnownHostsPath sets the OpenSSH known_hosts file used for verification.
func (a *App) SetKnownHostsPath(path string) {
	a.knownHostsPath = path
}

func (a *App) approveHostKey(hostname, keyType, fingerprint string) bool {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  a.Window,
		Type:    mygo.MessageWarning,
		Title:   "Unknown host key",
		Message: "Trust the key for " + hostname + "?",
		Detail:  keyType + "\n" + fingerprint,
		Buttons: []string{"Trust and connect", "Cancel"},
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
	})
	a.saveErr = err
	return err
}

func (a *App) appearance(dark bool) (*ui.Theme, theme.Palette) {
	if a.theme == nil || a.themeDark != dark {
		a.themeDark = dark
		a.theme = theme.For(dark)
		a.colors = theme.Colors(dark)
	}
	return a.theme, a.colors
}

// View renders the full application window.
func (a *App) View(c *ui.Context) {
	a.shell(c)
}
