package app

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"golang.org/x/crypto/ssh"

	"netdog/internal/database"
	"netdog/internal/domain"
	"netdog/internal/i18n"
	sshTransport "netdog/internal/transport/ssh"
)

type databaseWorkspace struct {
	connections   []domain.DatabaseConnection
	loaded        bool
	loadError     error
	draft         *domain.DatabaseConnection
	deleteID      string
	picking       bool
	editFiles     bool
	pickerVersion uint64
	notice        i18n.Message
	sessions      map[string]*databaseSession
	closeID       string
	savedQuery    string
}

type databaseSession struct {
	id            string
	ctx           context.Context
	cancel        context.CancelFunc
	operation     context.CancelFunc
	config        domain.DatabaseConnection
	client        *database.Client
	tunnel        *ssh.Client
	temporaryFile string
	copyChanged   bool
	savingRow     bool

	objects                   []database.Object
	moreObjects               bool
	objectSearch              string
	object                    *database.Object
	columns                   []database.Column
	offset                    int
	previousOffsets           []int
	filter, appliedFilter     database.Filter
	result                    database.Result
	browseResult, queryResult database.Result
	browse                    bool
	rowEdit                   *databaseRowDraft
	exporting                 bool
	grid                      ui.ListState
	resultVersion             uint64
	refocusGrid               bool
	row                       int
	details                   bool
	console                   bool
	schema                    bool
	chart                     bool
	series                    int
	chartMode                 string
	sql                       editor.State
	notice                    i18n.Message
	failed                    bool
}

func (a *App) loadDatabaseConnections() {
	workspace := &a.database
	if workspace.loaded || a.store == nil {
		return
	}
	workspace.loaded = true
	workspace.connections, workspace.loadError = a.store.LoadDatabaseConnections()
}

func (a *App) saveDatabaseConnections(connections []domain.DatabaseConnection) bool {
	workspace := &a.database
	if workspace.loadError != nil {
		return false
	}
	if a.store == nil {
		workspace.notice = i18n.M("Database connections cannot be saved until the vault is available.")
		return false
	}
	if err := a.store.SaveDatabaseConnections(connections); err != nil {
		workspace.notice = i18n.M("Could not save database connections: %s", err)
		return false
	}
	workspace.connections, workspace.notice = connections, i18n.Message{}
	return true
}

func (a *App) saveDatabaseDraft() {
	workspace := &a.database
	config, err := workspace.draft.Normalize()
	if err != nil {
		workspace.notice = i18n.M(err.Error())
		return
	}
	updated := slices.Clone(workspace.connections)
	index := slices.IndexFunc(updated, func(saved domain.DatabaseConnection) bool { return saved.ID == config.ID })
	if config.ID == "" {
		config.ID = rand.Text()
		updated = append(updated, config)
	} else if index >= 0 {
		updated[index] = config
	} else {
		return
	}
	if a.saveDatabaseConnections(updated) {
		workspace.draft = nil
	}
}

func (a *App) disconnectDatabase(id string) {
	session := a.database.sessions[id]
	if session == nil {
		return
	}
	delete(a.database.sessions, id)
	if a.database.closeID == id {
		a.database.closeID = ""
	}
	session.cancel()
	// A connection still being opened is owned by the worker until it is handed off.
	if session.client != nil {
		client, tunnel, file := session.client, session.tunnel, session.temporaryFile
		go closeDatabaseResources(client, tunnel, file)
	}
}

func closeDatabaseResources(client *database.Client, tunnel *ssh.Client, file string) {
	if tunnel != nil {
		_ = tunnel.Close()
	}
	if client != nil {
		_ = client.Close()
	}
	if file != "" {
		_ = os.Remove(file)
	}
}

func (a *App) connectDatabase(config domain.DatabaseConnection, temporaryFile string) {
	workspace := &a.database
	config, err := config.Normalize()
	if config.Name == "" {
		config.Name = a.T("Databases (Beta)")
		if config.File != "" {
			config.Name = filepath.Base(config.File)
		}
	}
	id := a.newSessionID()
	ctx, cancel := context.WithCancel(context.Background())
	session := &databaseSession{id: id, ctx: ctx, cancel: cancel, config: config, temporaryFile: temporaryFile, row: -1}
	workspace.sessions[id], workspace.notice = session, i18n.Message{}
	a.addSessionTab(domain.Session{ID: id, Kind: domain.SessionDatabase, Title: config.Name})
	fail := func(notice i18n.Message) {
		session.operation = nil
		session.notice, session.failed = notice, true
		cancel()
		a.setSessionError(id, notice.Text("en"))
	}
	if err != nil {
		fail(i18n.M(err.Error()))
		closeDatabaseResources(nil, nil, temporaryFile)
		return
	}
	ref := databaseConnectionRef(config.ID)
	if ref.ID == "" && config.Engine == domain.SQLite && temporaryFile == "" && filepath.IsAbs(config.File) {
		ref = domain.ConnectionRef{Kind: domain.SQLiteFileConnection, ID: filepath.Clean(config.File)}
	}
	a.trackRecentConnection(id, ref)
	var route []domain.Host
	if config.JumpHostID != "" {
		host, available := a.savedSSHHost(config.JumpHostID)
		if !available {
			fail(i18n.M("Unavailable jump host"))
			closeDatabaseResources(nil, nil, temporaryFile)
			return
		}
		route, err = a.sshRoute(host)
		if err != nil {
			fail(i18n.M("Could not connect to database: %s", err))
			closeDatabaseResources(nil, nil, temporaryFile)
			return
		}
	}
	opCtx, done := context.WithCancel(ctx)
	session.operation = done
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	example := "SELECT 1;"
	if config.Engine == domain.Oracle {
		example = "SELECT 1 FROM DUAL;"
	}
	session.sql.Buffer = editor.NewBuffer(example)
	session.sql.Buffer.SetLanguage(editor.LanguageFor("query.sql"))
	go func() {
		defer done()
		var tunnel *ssh.Client
		var dial database.Dial
		var client *database.Client
		var connectErr error
		if len(route) > 0 {
			tunnel, connectErr = sshTransport.DialClientRouteWithApproval(opCtx, route, known, verify, a.approveHostKey)
			if tunnel != nil {
				dial = tunnel.DialContext
			}
		}
		if connectErr == nil {
			client, connectErr = database.Open(opCtx, config, dial)
		}
		var objects []database.Object
		var more bool
		if connectErr == nil {
			objects, more, connectErr = client.Objects(opCtx)
		}
		handedOff := false
		a.update(func() {
			if workspace.sessions[id] != session {
				return
			}
			if opCtx.Err() != nil {
				fail(i18n.M("Connection canceled."))
				return
			}
			if connectErr != nil {
				fail(i18n.M("Could not connect to database: %s", connectErr))
				return
			}
			handedOff = true
			session.operation = nil
			session.client, session.tunnel, session.objects, session.moreObjects = client, tunnel, objects, more
			a.setSessionStatus(id, domain.SessionConnected)
		})
		if !handedOff {
			closeDatabaseResources(client, tunnel, temporaryFile)
		}
	}()
}

func (a *App) chooseSQLiteFile() {
	workspace := &a.database
	if workspace.picking {
		return
	}
	workspace.picking = true
	workspace.pickerVersion++
	version := workspace.pickerVersion
	draft := workspace.draft
	editable := workspace.editFiles
	parent, title, mobile := a.Window, a.T("Open SQLite file"), a.mobile != nil
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title})
		a.update(func() {
			if workspace.pickerVersion != version || a.Section != SectionDatabase || workspace.draft != draft {
				if mobile {
					for _, path := range paths {
						_ = os.Remove(path)
					}
				}
				if workspace.pickerVersion == version {
					workspace.picking = false
				}
				return
			}
			workspace.picking = false
			if err != nil {
				workspace.notice = i18n.M("Could not open the database file picker.")
				return
			}
			if len(paths) == 0 {
				return
			}
			if workspace.draft != nil {
				workspace.draft.File = paths[0]
				return
			}
			temporary := ""
			if mobile {
				temporary = paths[0]
			}
			a.connectDatabase(domain.DatabaseConnection{Engine: domain.SQLite, File: paths[0], AllowEdits: editable}, temporary)
		})
	}()
}

func (a *App) runDatabaseOperation(session *databaseSession, work func(context.Context) (func(), error)) {
	if session.client == nil || session.operation != nil {
		return
	}
	ctx, cancel := context.WithCancel(session.ctx)
	session.operation, session.notice, session.failed = cancel, i18n.Message{}, false
	go func() {
		defer cancel()
		apply, err := work(ctx)
		a.update(func() {
			if a.database.sessions[session.id] != session {
				return
			}
			session.operation = nil
			session.savingRow = false
			switch {
			case ctx.Err() != nil:
				session.notice = i18n.M("Stopped waiting for the database.")
			case errors.Is(err, context.DeadlineExceeded):
				session.notice, session.failed = i18n.M("Database request timed out."), true
			case err != nil:
				session.notice, session.failed = i18n.M("Database request failed: %s", a.T(err.Error())), true
			case apply != nil:
				apply()
			}
		})
	}()
}

func (s *databaseSession) setResult(result database.Result) {
	s.result = result
	s.resultVersion++
	s.refocusGrid = false
	s.grid = ui.ListState{Selected: &s.row}
	s.row, s.details, s.chart, s.series = -1, false, false, 0
}

func (a *App) databaseObject(session *databaseSession, object database.Object) {
	a.runDatabaseOperation(session, func(ctx context.Context) (func(), error) {
		columns, err := session.client.Columns(ctx, object)
		if err != nil {
			return nil, err
		}
		result, err := session.client.Page(ctx, object, columns, 0, database.Filter{})
		if err != nil {
			return nil, err
		}
		return func() {
			session.object, session.columns, session.offset = &object, columns, 0
			session.previousOffsets = nil
			session.console, session.schema, session.browse = false, false, true
			session.filter, session.appliedFilter = database.Filter{}, database.Filter{}
			session.browseResult = result
			session.setResult(result)
		}, nil
	})
}

func (a *App) databasePage(session *databaseSession, offset int, filter database.Filter, reset bool) {
	if session.object == nil {
		return
	}
	object, columns := *session.object, session.columns
	a.runDatabaseOperation(session, func(ctx context.Context) (func(), error) {
		result, err := session.client.Page(ctx, object, columns, offset, filter)
		return func() {
			switch {
			case reset:
				session.previousOffsets = nil
			case offset > session.offset:
				session.previousOffsets = append(session.previousOffsets, session.offset)
			case len(session.previousOffsets) > 0:
				session.previousOffsets = session.previousOffsets[:len(session.previousOffsets)-1]
			}
			session.offset, session.appliedFilter = offset, filter
			session.browseResult = result
			session.setResult(result)
		}, err
	})
}

func (a *App) databaseQuery(session *databaseSession) {
	statement := session.sql.Buffer.String()
	a.runDatabaseOperation(session, func(ctx context.Context) (func(), error) {
		result, err := session.client.Query(ctx, statement)
		return func() { session.queryResult = result; session.setResult(result) }, err
	})
}

func (a *App) refreshDatabaseObjects(session *databaseSession) {
	search := session.objectSearch
	a.runDatabaseOperation(session, func(ctx context.Context) (func(), error) {
		objects, more, err := session.client.SearchObjects(ctx, search)
		return func() { session.objects, session.moreObjects = objects, more }, err
	})
}

func isSQLiteDatabaseFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".db", ".sqlite", ".sqlite3", ".db3":
		return true
	}
	return false
}

func (a *App) openLocalSQLiteFile(path string) {
	a.connectDatabase(domain.DatabaseConnection{Engine: domain.SQLite, File: path, AllowEdits: a.database.editFiles}, "")
}
