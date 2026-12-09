package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"netdog/internal/database"
	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/theme"
)

func (a *App) databaseView(c *ui.Context, colors theme.Palette, mobile bool) {
	a.loadDatabaseConnections()
	workspace := &a.database
	c = c.Key("database-workspace")
	background := colors.Panel
	if workspace.draft == nil {
		background = a.appCanvas(c, background)
	}
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Background(background).Children(func() {
		if workspace.draft != nil {
			ui.Text(c, a.T("Databases (Beta)")).Bold().FontSize(22).Padding(14, 18)
			ui.Divider(c).Background(c.Theme().Border)
		}
		if workspace.draft != nil {
			a.databaseEditor(c, mobile)
		} else {
			a.databaseConnectionsView(c, colors, mobile)
			a.databaseDeleteView(c)
		}
	})
}

func (a *App) databaseTab(c *ui.Context, session *databaseSession, wide bool) {
	page := ui.Column(c).Fill().MinWidth(0).MinHeight(0)
	if a.mobile != nil && a.appBackgroundVisible(c) {
		page.Background(c.Theme().Background)
	}
	page.Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, session.config.Name).Bold().FontSize(20).SingleLine().Grow(1).MinWidth(0)
			if session.operation != nil && !session.savingRow && ui.Button(c, a.T("Cancel request")).Height(40).Clicked() {
				session.operation()
			}
			if ui.Button(c, a.T("Disconnect")).Height(40).Disabled(!session.canClose()).Clicked() {
				a.CloseSession(session.id)
				c.Invalidate()
			}
		})
		ui.Divider(c)
		if a.database.sessions[session.id] != session {
			return
		}
		switch {
		case session.client == nil:
			if session.notice.Empty() {
				ui.Text(c, a.T("Connecting to %s…", string(session.config.Engine))).Padding(12)
			} else {
				ui.Text(c, session.notice.Text(a.Locale())).TextColor(c.Theme().Danger).Padding(12)
			}
		default:
			if session.temporaryFile != "" && session.config.AllowEdits {
				a.databaseCopyActions(c, session)
			}
			a.databaseSessionView(c, session, wide)
		}
	})
}

func (a *App) databaseConnectionsView(c *ui.Context, colors theme.Palette, mobile bool) {
	workspace := &a.database
	var search *string
	if workspace.loadError == nil {
		search = &workspace.savedQuery
	}
	a.connectionListPage(c, colors, "Databases (Beta)", "Saved database connections", "Search saved connections", search,
		func(c *ui.Context, height float32) {
			if mobile {
				a.serviceBackButton(c.Key("back"), height)
			}
			add := a.T("Add database")
			if connectionToolbarButton(c.Key("add"), iconPlus, add, add, height).
				Disabled(workspace.picking || workspace.loadError != nil).Clicked() {
				workspace.draft = &domain.DatabaseConnection{Engine: domain.PostgreSQL, TLS: true}
				workspace.notice = i18n.Message{}
				c.Invalidate()
			}
			open := a.T("Open SQLite file")
			if connectionToolbarButton(c.Key("open-file"), iconFile, open, open, height).Disabled(workspace.picking).Clicked() {
				a.chooseSQLiteFile()
			}
			if workspace.loadError == nil {
				a.connectionGroupButton(c.Key("groups"), SectionDatabase, domain.ConnectionRef{})
			}
		}, func(c *ui.Context) {
			label := "Allow editing when opening database files"
			if mobile {
				label = "Edit a copy of the SQLite file"
			}
			ui.Checkbox(c, &workspace.editFiles, a.T(label)).Disabled(workspace.picking)
			if workspace.loadError != nil {
				ui.Text(c, a.T("Could not load database connections: %s", workspace.loadError)).TextColor(c.Theme().Danger)
				return
			}
			query := strings.ToLower(strings.TrimSpace(workspace.savedQuery))
			connections := workspace.connections
			if query != "" {
				connections = slices.DeleteFunc(slices.Clone(connections), func(conn domain.DatabaseConnection) bool {
					return !a.matchesConnection(savedDatabaseConnection(&conn), query)
				})
			}
			if len(connections) == 0 {
				message := "No database connections saved."
				if query != "" {
					message = "No matching connections."
				}
				a.serviceEmptyState(c, message)
			}
			drawGroupedConnections(a, c, connections, query != "", func(conn domain.DatabaseConnection) string {
				return a.connectionGroups.Name(databaseConnectionRef(conn.ID), "")
			}, connectionCards[domain.DatabaseConnection], func(c *ui.Context, config domain.DatabaseConnection) {
				a.databaseConnectionCard(c.Key(config.ID), colors, config, true, false)
			})
		})
}

func (a *App) databaseConnectionCard(c *ui.Context, colors theme.Palette, config domain.DatabaseConnection, manage, recent bool) {
	workspace := &a.database
	conn := savedDatabaseConnection(&config)
	icon, tint := databaseBrandIcon(config.Engine)
	supported := config.Engine.Supported()
	var actions func(*ui.Menu)
	if manage {
		actions = func(m *ui.Menu) {
			if supported && !workspace.picking && m.Item(a.T("Edit")).Chosen() {
				workspace.draft = &config
				workspace.notice = i18n.Message{}
			}
			if m.Item(a.T("Change group…")).Chosen() {
				a.openConnectionGroupDialog(SectionDatabase, conn.Ref)
			}
			m.Separator()
			if m.Item(a.T("Delete")).Chosen() {
				workspace.deleteID = config.ID
				workspace.notice = i18n.Message{}
			}
		}
	}
	connectionCardSlot(c).Children(func() {
		content := connectionCardContent{name: conn.name, protocol: conn.protocol, address: conn.detail, showProtocol: true,
			badge: func() { connectionIconBadge(c, icon, tint) }}
		if !recent {
			content.groupRef = conn.Ref
		}
		if !supported {
			content.status = a.T("This database engine is no longer supported.")
		}
		a.connectionCard(c, colors, content, supported && (!manage || !workspace.picking), false, a.T("Actions for database %s", conn.name), actions,
			func() { a.connectDatabase(config, "") })
	})
}

func (a *App) databaseDeleteView(c *ui.Context) {
	workspace := &a.database
	if workspace.deleteID == "" {
		return
	}
	index := slices.IndexFunc(workspace.connections, func(conn domain.DatabaseConnection) bool { return conn.ID == workspace.deleteID })
	if index < 0 {
		workspace.deleteID = ""
		return
	}
	name := savedDatabaseConnection(&workspace.connections[index]).name
	width, _ := c.Size()
	title := a.T("Delete database connection?")
	open := true
	ui.Modal(c.Key("delete-database"), &open, func() {
		ui.Column(c).Width(min(360, max(180, width-48))).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, name)
			if !workspace.notice.Empty() {
				ui.Text(c, workspace.notice.Text(a.Locale())).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Wrap().Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, a.T("Confirm deletion")).Height(44).Clicked() && open {
					open = !a.saveDatabaseConnections(slices.Delete(slices.Clone(workspace.connections), index, index+1))
				}
			})
		})
	}).Label(title)
	if !open {
		workspace.deleteID = ""
		c.Invalidate()
	}
}

func (a *App) databaseEditor(c *ui.Context, mobile bool) {
	workspace, draft := &a.database, a.database.draft
	ui.Scroll(c.Key("database-editor")).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(620).Gap(8).Padding(12).Children(func() {
			field := func(value *string, label, hint string, secret bool) {
				ui.Column(c.Key(label)).FillWidth().Gap(4).Children(func() {
					ui.Text(c, a.T(label)).FontSize(12)
					input := ui.TextInput(c, value).Label(a.T(label)).Placeholder(hint).FillWidth().Height(44)
					if secret {
						input.Password()
					}
				})
			}
			engines := []domain.DatabaseEngine{domain.PostgreSQL, domain.MySQL, domain.MariaDB,
				domain.Oracle, domain.SQLServer, domain.MongoDB, domain.Redis}
			if !mobile || draft.Engine == domain.SQLite {
				engines = append(engines, domain.SQLite)
			}
			ui.Text(c, a.T("Database engine")).FontSize(12)
			ui.PopoverMenuButton(c, string(draft.Engine), func(menu *ui.Menu) {
				for _, engine := range engines {
					if menu.Item(string(engine)).Radio(engine == draft.Engine).Chosen() && engine != draft.Engine {
						*draft = domain.DatabaseConnection{ID: draft.ID, Name: draft.Name, Engine: engine, TLS: true}
					}
				}
			}).Label(a.T("Database engine")).Height(44).FillWidth().Justify(ui.SpaceBetween)
			field(&draft.Name, "Name", "", false)
			if draft.Engine == domain.SQLite {
				if !mobile && ui.Button(c, a.T("Choose SQLite file")).Height(44).Disabled(workspace.picking).Clicked() {
					a.chooseSQLiteFile()
				}
				ui.Text(c, draft.File).FontSize(12).SingleLine()
			} else {
				field(&draft.Host, "Database server", "db.example.com", false)
				field(&draft.Port, "Database port", draft.Engine.DefaultPort(), false)
				switch draft.Engine {
				case domain.Oracle:
					field(&draft.Database, "Oracle service name", "FREEPDB1", false)
				case domain.Redis:
					field(&draft.Database, "Redis database index", "0", false)
				default:
					field(&draft.Database, "Database name", "", false)
				}
				field(&draft.Username, "Username", "", false)
				field(&draft.Password, "Password", "", true)
				if draft.Engine == domain.MongoDB {
					field(&draft.AuthDatabase, "Authentication database", draft.Database, false)
				}
				ui.Checkbox(c, &draft.TLS, a.T("Use TLS and verify the server"))
				a.databaseJumpHost(c, draft)
			}
			if draft.Engine.SQL() {
				ui.Checkbox(c, &draft.AllowEdits, a.T("Allow editing table data"))
			}
			if draft.Engine != domain.SQLite {
				label := "Use a database account with read-only permissions."
				if draft.AllowEdits {
					label = "The database account needs UPDATE permission for the tables you edit."
				}
				ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					workspace.draft = nil
					workspace.notice = i18n.Message{}
				}
				if ui.PrimaryButton(c, a.T("Save")).Height(44).Disabled(workspace.picking).Clicked() && workspace.draft != nil {
					a.saveDatabaseDraft()
				}
			})
		})
	})
}

func (a *App) databaseJumpHost(c *ui.Context, config *domain.DatabaseConnection) {
	labels, ids := []string{a.T("Direct connection")}, []string{""}
	selected := labels[0]
	for _, host := range a.Hosts {
		if domain.NormalizeHost(host).Protocol != domain.ProtocolSSH {
			continue
		}
		label := host.Label + " · " + host.Address()
		if slices.Contains(labels, label) {
			label += " [" + host.ID + "]"
		}
		labels, ids = append(labels, label), append(ids, host.ID)
		if host.ID == config.JumpHostID {
			selected = label
		}
	}
	if !slices.Contains(ids, config.JumpHostID) {
		selected = a.T("Unavailable jump host")
		labels, ids = append(labels, selected), append(ids, config.JumpHostID)
	}
	ui.Text(c, a.T("Jump host")).FontSize(12)
	if ui.Select(c, &selected, labels).Label(a.T("Jump host")).Height(44).FillWidth().Changed() {
		if i := slices.Index(labels, selected); i >= 0 {
			config.JumpHostID = ids[i]
		}
	}
}

func (a *App) databaseSessionView(c *ui.Context, session *databaseSession, wide bool) {
	busy := session.operation != nil || session.rowEdit != nil
	engine := session.config.Engine
	listLabel, prompt, _, _ := databaseObjectLabels(engine)
	ui.Row(c).Gap(8).FillWidth().Padding(6, 12).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, a.T(listLabel)).MinWidth(0).Height(40).Disabled(busy || !session.console && !session.browse).Clicked() {
			session.console, session.browse, session.schema = false, false, false
			session.setResult(session.browseResult)
		}
		if engine.SQL() && ui.Button(c, a.T("SQL query")).MinWidth(0).Height(40).Disabled(busy || session.console).Clicked() {
			session.console, session.schema = true, false
			session.setResult(session.queryResult)
		}
		if wide {
			label := "Read only"
			if session.config.AllowEdits {
				label = "Row editing enabled"
			}
			ui.Text(c, a.T(label)).Grow(1).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
		}
	})
	if session.operation != nil && !session.console {
		ui.Text(c, a.T("Waiting for database…")).Padding(4, 12).FontSize(12).TextColor(c.Theme().TextMuted)
	} else if !session.notice.Empty() {
		color := c.Theme().TextMuted
		if session.failed {
			color = c.Theme().Danger
		}
		ui.Text(c, session.notice.Text(a.Locale())).Padding(4, 12).FontSize(12).TextColor(color).Selectable()
	}
	if session.rowEdit != nil {
		a.databaseRowEditor(c, session)
		return
	}
	if !wide && !session.console && !session.browse {
		a.databaseObjectList(c, session)
		return
	}
	ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
		if wide {
			ui.Column(c).Width(220).Shrink(0).MinHeight(0).Background(c.Theme().Surface).Children(func() { a.databaseObjectList(c, session) })
			ui.Divider(c).Width(1).FillHeight()
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Children(func() {
			switch {
			case session.console:
				a.databaseConsole(c, session)
			case session.object != nil && session.browse:
				a.databaseBrowser(c, session)
			default:
				ui.Text(c, a.T(prompt)).Padding(12).TextColor(c.Theme().TextMuted)
			}
		})
	})
}

func databaseObjectLabels(engine domain.DatabaseEngine) (title, choose, search, empty string) {
	switch engine {
	case domain.MongoDB:
		return "Collections", "Choose a collection.", "Search collections", "No matching collections."
	case domain.Redis:
		return "Redis keys", "Choose a Redis key.", "Search Redis keys", "No matching Redis keys."
	default:
		return "Tables and views", "Choose a table or view.", "Search tables and views", "No matching tables or views."
	}
}

func (a *App) databaseObjectList(c *ui.Context, session *databaseSession) {
	title, _, searchLabel, empty := databaseObjectLabels(session.config.Engine)
	redis := session.config.Engine == domain.Redis
	ui.Row(c).FillWidth().Gap(6).Padding(8).Children(func() {
		search := ui.TextInput(c, &session.objectSearch).Label(a.T(searchLabel)).Placeholder(a.T(searchLabel)).Grow(1).MinWidth(0).Height(40)
		label, button := "Refresh", "↻"
		if redis {
			label, button = "Search", a.T("Search")
		}
		if (ui.Button(c, button).Label(a.T(label)).Height(40).Disabled(session.operation != nil).Clicked() || redis && search.Submitted()) && session.operation == nil {
			a.refreshDatabaseObjects(session)
		}
	})
	if session.moreObjects {
		label := a.T("Showing the first %d database objects.", 2000)
		if redis {
			label = a.T("Redis scan limit reached. Refine the key search.")
		}
		ui.Text(c, label).FontSize(12).Padding(6)
	}
	search := strings.ToLower(strings.TrimSpace(session.objectSearch))
	items := session.objects
	if !redis && search != "" {
		items = nil
		for _, object := range session.objects {
			if strings.Contains(strings.ToLower(object.DisplayName()), search) {
				items = append(items, object)
			}
		}
	}
	if len(items) == 0 {
		ui.Text(c, a.T(empty)).Padding(8).TextColor(c.Theme().TextMuted)
		return
	}
	table := ui.Table(c, nil, []ui.TableColumn{{Title: a.T(title)}}, len(items), func(row, col int) {
		object := items[row]
		button := ui.ButtonBase(c.Key(object)).Label(object.DisplayName()).Height(40).FillWidth().MinWidth(0).Justify(ui.Start).Padding(4, 8).Disabled(session.operation != nil)
		if session.object != nil && *session.object == object && session.browse && !session.console {
			button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				icon := iconDatabase
				if object.View {
					icon = iconFile
				}
				ui.Icon(c, icon).FontSize(13)
				ui.Text(c, object.DisplayName()).SingleLine().MinWidth(0).Tooltip(object.DisplayName())
			})
		})
		if button.Clicked() {
			a.databaseObject(session, object)
		}
	})
	table.Grow(1).FillWidth().MinHeight(0)
}

func (a *App) databaseBrowser(c *ui.Context, session *databaseSession) {
	busy := session.operation != nil
	engine := session.config.Engine
	ui.Row(c).Padding(6, 12).Gap(8).FillWidth().AlignItems(ui.Center).Children(func() {
		name := session.object.DisplayName()
		ui.Text(c, name).Bold().SingleLine().Grow(1).MinWidth(0).Tooltip(name)
		label := "Table structure"
		if session.schema {
			label = "Table data"
		}
		if engine.SQL() && ui.Button(c, a.T(label)).Height(40).Clicked() {
			session.schema = !session.schema
		}
		if engine == domain.Redis && ui.Button(c, a.T("Refresh")).Height(40).Disabled(busy).Clicked() {
			a.databaseObject(session, *session.object)
		}
	})
	if session.schema {
		cols := []ui.TableColumn{{Title: a.T("Column"), Width: 128}, {Title: a.T("Data type"), Width: 116}, {Title: a.T("Nullable"), Width: 85}, {Title: a.T("Primary key"), Width: 100}}
		ui.Table(c, nil, cols, len(session.columns), func(row, col int) {
			field := session.columns[row]
			value := []string{field.Name, field.Type, a.databaseYesNo(field.Nullable), a.databaseYesNo(field.PrimaryKey)}[col]
			ui.Text(c, value).SingleLine().Tooltip(value)
		}).Grow(1).FillWidth().MinHeight(0)
		return
	}
	if engine == domain.Redis {
		ttl := a.T("No expiration")
		if session.result.TTLMillis >= 0 {
			ttl = a.T("TTL %d ms", session.result.TTLMillis)
		}
		ui.Text(c, session.result.ValueType+" · "+ttl).FontSize(12).Padding(4, 12)
		if len(session.result.Columns) == 0 {
			ui.Text(c, a.T("Preview is unavailable for this Redis value type.")).Padding(8, 12)
			return
		}
	} else {
		ui.Row(c).Padding(4, 12).Gap(6).FillWidth().AlignItems(ui.Center).Children(func() {
			label, placeholder := "Contains", a.T("Contains")
			if engine == domain.MongoDB {
				label, placeholder = "MongoDB JSON filter", `{"status":"running"}`
			} else {
				fields := make([]string, len(session.columns))
				for i, field := range session.columns {
					fields[i] = field.Name
				}
				if session.filter.Column == "" && len(fields) > 0 {
					session.filter.Column = fields[0]
				}
				ui.Select(c, &session.filter.Column, fields).Label(a.T("Filter column")).Width(112).MinWidth(0).Height(40)
			}
			filter := ui.TextInput(c, &session.filter.Contains).Label(a.T(label)).Placeholder(placeholder).Grow(1).MinWidth(0).Height(40)
			if (ui.Button(c, a.T("Filter")).Height(40).Disabled(busy).Clicked() || filter.Submitted()) && !busy {
				a.databasePage(session, 0, session.filter, true)
			}
		})
	}
	ui.Row(c).Padding(4, 12).Gap(6).FillWidth().AlignItems(ui.Center).Children(func() {
		if ui.Button(c, a.T("Previous")).Height(40).Disabled(busy || len(session.previousOffsets) == 0).Clicked() {
			a.databasePage(session, session.previousOffsets[len(session.previousOffsets)-1], session.appliedFilter, false)
		}
		if ui.Button(c, a.T("Next")).Height(40).Disabled(busy || !session.result.More || len(session.result.Rows) == 0).Clicked() {
			a.databasePage(session, session.offset+len(session.result.Rows), session.appliedFilter, false)
		}
		if len(session.result.Rows) > 0 {
			ui.Text(c, a.T("Rows %d–%d", session.offset+1, session.offset+len(session.result.Rows))).FontSize(12).Grow(1).MinWidth(0).SingleLine()
		}
	})
	a.databaseResult(c, session)
}

func (a *App) databaseYesNo(value bool) string {
	if value {
		return a.T("Yes")
	}
	return a.T("No")
}

func (a *App) databaseConsole(c *ui.Context, session *databaseSession) {
	ui.Row(c).Gap(8).Padding(4, 12).FillWidth().AlignItems(ui.Center).Children(func() {
		if ui.PrimaryButton(c, a.T("Run query")).Height(40).Disabled(session.operation != nil).Clicked() {
			a.databaseQuery(session)
		}
		if session.operation != nil {
			ui.Spinner(c.Key("query-busy")).Size(16, 16).Label(a.T("Running query…"))
		}
		ui.Text(c, a.T("One read-only SELECT per run.")).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).SingleLine()
	})
	editor.View(c.Key("database-sql"), &session.sql).Label(a.T("SQL query")).Height(112).MinHeight(60).FillWidth()
	ui.Divider(c)
	a.databaseResult(c, session)
}

func (a *App) databaseResult(c *ui.Context, session *databaseSession) {
	result := session.result
	mode := "table"
	direction := float32(-6)
	if session.details && session.row >= 0 && session.row < len(result.Rows) {
		mode, direction = "details", 6
	} else if session.chart {
		mode, direction = "chart", 6
	}
	ui.Box(c.Key("database-result-clip")).Grow(1).FillWidth().MinHeight(0).Clip().Children(func() {
		body := ui.Column(c.Key("database-result-body")).Fill().MinHeight(0).MinWidth(0)
		contentMotionFor(c, body, session.resultVersion, true, ui.Pose{Fade: .30}, 140*time.Millisecond)
		body.Children(func() {
			if len(result.Columns) == 0 {
				return
			}
			page := ui.Column(c.Key("result-mode")).Fill().MinHeight(0).MinWidth(0)
			contentMotionFor(c, page, mode, true, ui.Pose{X: direction, Fade: .22}, 160*time.Millisecond)
			page.Children(func() {
				switch mode {
				case "details":
					a.databaseRowDetails(c, session)
				case "chart":
					a.databaseChartView(c, session)
				default:
					a.databaseResultTable(c, session)
				}
			})
		})
	})
}

func (a *App) databaseResultTable(c *ui.Context, session *databaseSession) {
	result := session.result
	if len(result.Rows) > 0 {
		a.databaseResultActions(c, session)
	}
	if result.Truncated || session.console && result.More {
		ui.Text(c, a.T("Some result data reached the display limit.")).Padding(4, 12).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	if len(result.Rows) == 0 {
		ui.Text(c, a.T("No rows returned.")).Padding(8, 12)
	}
	columns := make([]ui.TableColumn, len(result.Columns))
	for i, name := range result.Columns {
		if !session.config.Engine.SQL() {
			name = a.T(name)
		}
		columns[i] = ui.TableColumn{ID: strconv.Itoa(i), Title: name, Width: 140, MinWidth: 56}
	}
	grid := ui.Table(c.Key("database-results"), &session.grid, columns, len(result.Rows), func(row, col int) {
		cell := result.Rows[row][col]
		label := a.databaseCellText(cell)
		text := ui.Text(c, label).Font("monospace").FontSize(12).SingleLine()
		if cell.Null || cell.Binary {
			text.TextColor(c.Theme().TextMuted)
		}
	}).Label(a.T("Query results")).Grow(1).FillWidth().MinHeight(0)
	if session.refocusGrid {
		session.refocusGrid = false
		grid.Focus()
	}
	if grid.Submitted() && session.row >= 0 && session.row < len(result.Rows) {
		session.details = true
	}
}

func (a *App) databaseResultActions(c *ui.Context, session *databaseSession) {
	if session.config.AllowEdits && !session.console {
		row, editable := session.result.EditableRow(session.row)
		ui.Row(c).Gap(6).Padding(4, 12).FillWidth().AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, a.T("Edit row")).Height(40).Disabled(!editable || session.operation != nil || session.exporting).Clicked() {
				a.editDatabaseRow(session, row)
			}
			if session.row >= 0 && !editable {
				ui.Text(c, a.T("Editing requires a table row with a supported primary key and editable fields.")).
					FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
			}
		})
	}
	ui.Row(c).Gap(6).Padding(4, 12).FillWidth().Children(func() {
		if ui.Button(c, a.T("Row details")).Height(40).MinWidth(0).Disabled(session.row < 0 || session.row >= len(session.result.Rows)).Clicked() {
			session.details = true
		}
		if session.config.Engine.SQL() && ui.Button(c, a.T("Chart")).Height(40).MinWidth(0).Clicked() {
			session.chart = true
		}
		if ui.Button(c, a.T("Export CSV")).Height(40).MinWidth(0).Disabled(session.exporting).Clicked() {
			a.exportDatabaseCSV(session)
		}
	})
}

func (a *App) databaseRowDetails(c *ui.Context, session *databaseSession) {
	if ui.Button(c, a.T("Back to results")).Height(40).Margin(4, 12).Clicked() {
		session.details = false
		session.refocusGrid = true
	}
	result := session.result
	ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.Column(c).Gap(6).Padding(12).FillWidth().Children(func() {
			for i, cell := range result.Rows[session.row] {
				name := result.Columns[i]
				if !session.config.Engine.SQL() {
					name = a.T(name)
				}
				ui.Column(c.Key(i)).FillWidth().Padding(8).Gap(3).Radius(6).Background(c.Theme().Surface).Children(func() {
					ui.Text(c, name).FontSize(12).Bold()
					ui.Text(c, a.databaseCellText(cell)).Font("monospace").FillWidth()
				})
			}
		})
	})
}

func (a *App) databaseCellText(cell database.Cell) string {
	switch {
	case cell.Null:
		return "NULL"
	case cell.Binary:
		return a.T("Binary · %s bytes", cell.Text)
	case cell.Truncated:
		return cell.Text + "…"
	default:
		return cell.Text
	}
}
