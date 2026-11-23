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
	session       *databaseSession
}

type databaseSession struct {
	ctx           context.Context
	close         context.CancelFunc
	operation     context.CancelFunc
	config        domain.DatabaseConnection
	client        *database.Client
	tunnel        *ssh.Client
	temporaryFile string
	copyChanged   bool
	discardCopy   bool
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

func (a *App) disconnectDatabase() {
	workspace := &a.database
	session := workspace.session
	workspace.session = nil
	if session == nil {
		return
	}
	session.close()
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
	if err != nil {
		workspace.notice = i18n.M(err.Error())
		closeDatabaseResources(nil, nil, temporaryFile)
		return
	}
	var route []domain.Host
	if config.JumpHostID != "" {
		index := slices.IndexFunc(a.Hosts, func(host domain.Host) bool {
			return host.ID == config.JumpHostID && domain.NormalizeHost(host).Protocol == domain.ProtocolSSH
		})
		if index < 0 {
			workspace.notice = i18n.M("Unavailable jump host")
			closeDatabaseResources(nil, nil, temporaryFile)
			return
		}
		route, err = a.sshRoute(a.Hosts[index])
		if err != nil {
			workspace.notice = i18n.M("Could not connect to database: %s", err)
			closeDatabaseResources(nil, nil, temporaryFile)
			return
		}
	}
	a.disconnectDatabase()
	ctx, cancel := context.WithCancel(context.Background())
	opCtx, done := context.WithCancel(ctx)
	if config.Name == "" {
		config.Name = filepath.Base(config.File)
	}
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	session := &databaseSession{ctx: ctx, close: cancel, operation: done, config: config, temporaryFile: temporaryFile, row: -1}
	example := "SELECT 1;"
	if config.Engine == domain.Oracle {
		example = "SELECT 1 FROM DUAL;"
	}
	session.sql.Buffer = editor.NewBuffer(example)
	session.sql.Buffer.SetLanguage(editor.LanguageFor("query.sql"))
	workspace.session, workspace.notice = session, i18n.Message{}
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
			canceled := opCtx.Err() != nil
			if workspace.session != session || canceled || connectErr != nil {
				if workspace.session == session {
					workspace.session = nil
					cancel()
					if canceled {
						workspace.notice = i18n.M("Connection canceled.")
					} else {
						workspace.notice = i18n.M("Could not connect to database: %s", connectErr)
					}
				}
				return
			}
			handedOff = true
			session.operation = nil
			session.client, session.tunnel, session.objects, session.moreObjects = client, tunnel, objects, more
		})
		if !handedOff {
			closeDatabaseResources(client, tunnel, temporaryFile)
		}
	}()
}

func (a *App) chooseDatabaseFile(engine domain.DatabaseEngine) {
	workspace := &a.database
	if workspace.picking {
		return
	}
	workspace.picking = true
	workspace.pickerVersion++
	version := workspace.pickerVersion
	draft := workspace.draft
	editable := workspace.editFiles
	title := "Open SQLite file"
	if engine == domain.DuckDB {
		title = "Open DuckDB file"
	}
	parent, title, mobile := a.Window, a.T(title), a.mobile != nil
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
			a.connectDatabase(domain.DatabaseConnection{Engine: engine, File: paths[0], AllowEdits: editable}, temporary)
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
			if a.database.session != session {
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

func databaseFileEngine(name string) domain.DatabaseEngine {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".db", ".sqlite", ".sqlite3", ".db3":
		return domain.SQLite
	case ".duckdb", ".ddb":
		if database.DuckDBAvailable {
			return domain.DuckDB
		}
	}
	return ""
}

func (a *App) openLocalDatabaseFile(path string, engine domain.DatabaseEngine) {
	a.Section = SectionDatabase
	a.database.draft = nil
	a.connectDatabase(domain.DatabaseConnection{Engine: engine, File: path, AllowEdits: a.database.editFiles}, "")
}
