package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/database"
	"netdog/internal/i18n"
)

type databaseRowDraft struct {
	row    database.EditableRow
	fields []databaseFieldDraft
}

type databaseFieldDraft struct {
	field database.EditField
	value database.EditValue
}

func (a *App) editDatabaseRow(session *databaseSession, row database.EditableRow) {
	draft := &databaseRowDraft{row: row}
	for _, field := range row.Fields() {
		draft.fields = append(draft.fields, databaseFieldDraft{field, field.Value})
	}
	if len(draft.fields) > 0 {
		session.rowEdit = draft
		session.notice, session.failed = i18n.Message{}, false
	}
}

func (d *databaseRowDraft) changes() []database.CellEdit {
	var changes []database.CellEdit
	for _, field := range d.fields {
		value := field.value
		if value.Null {
			value.Text = ""
		}
		if value != field.field.Value {
			changes = append(changes, database.CellEdit{Index: field.field.Index, Value: value})
		}
	}
	return changes
}

func (a *App) databaseRowEditor(c *ui.Context, session *databaseSession) {
	draft := session.rowEdit
	busy := session.operation != nil || session.exporting
	ui.Row(c).Gap(8).Padding(6, 12).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("Edit row")).Bold().Grow(1).MinWidth(0).SingleLine()
		if ui.Button(c, a.T("Cancel")).Height(44).Disabled(busy).Clicked() {
			session.rowEdit = nil
			session.notice, session.failed = i18n.Message{}, false
		}
		changes := draft.changes()
		if ui.PrimaryButton(c, a.T("Save changes")).Height(44).Disabled(busy || len(changes) == 0).Clicked() {
			a.saveDatabaseRow(session, draft.row, changes)
			busy = true
		}
	})
	ui.Scroll(c.Key("database-edit-fields")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(660).Gap(12).Padding(12).Children(func() {
			for i := range draft.fields {
				field := &draft.fields[i]
				col := field.field.Column
				ui.Column(c.Key(col.Name)).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, col.Name).Bold().Grow(1).MinWidth(0).SingleLine()
						if col.Nullable {
							ui.Checkbox(c, &field.value.Null, a.T("Set NULL")).Disabled(busy)
						}
					})
					ui.Text(c, col.Type).FontSize(12).TextColor(c.Theme().TextMuted)
					if field.field.Multiline {
						ui.TextArea(c, &field.value.Text).Label(col.Name).Lines(2, 5).FillWidth().Disabled(busy || field.value.Null)
					} else {
						ui.TextInput(c, &field.value.Text).Label(col.Name).FillWidth().Height(44).Disabled(busy || field.value.Null)
					}
				})
			}
		})
	})
}

func (a *App) saveDatabaseRow(session *databaseSession, row database.EditableRow, changes []database.CellEdit) {
	if session.operation != nil || session.exporting || session.client == nil || session.object == nil {
		return
	}
	object, columns, offset, filter := *session.object, session.columns, session.offset, session.appliedFilter
	session.savingRow = true
	a.runDatabaseOperation(session, func(ctx context.Context) (func(), error) {
		if err := session.client.UpdateRow(ctx, row, changes); err != nil {
			return nil, err
		}
		result, refreshErr := session.client.Page(ctx, object, columns, offset, filter)
		return func() {
			session.rowEdit = nil
			session.copyChanged = session.temporaryFile != ""
			session.browseResult = result
			session.setResult(result)
			session.notice = i18n.M("Row saved.")
			if refreshErr != nil {
				session.notice, session.failed = i18n.M("Row saved. Could not reload the table: %s", refreshErr), true
			}
		}, nil
	})
}

func (a *App) databaseCopyActions(c *ui.Context, session *databaseSession) {
	ui.Column(c.Key("database-local-copy")).FillWidth().Gap(4).Padding(6, 12).Children(func() {
		label := "Editing a local copy."
		if session.copyChanged {
			label = "Save the edited copy to keep your changes."
		}
		ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(6).FillWidth().Children(func() {
			if ui.Button(c, a.T("Save database copy")).Height(40).
				Disabled(session.operation != nil || session.exporting || session.rowEdit != nil || !session.copyChanged).Clicked() {
				a.saveDatabaseCopy(session)
			}
			if session.discardCopy && ui.Button(c, a.T("Discard copy changes")).Height(40).Disabled(session.exporting || session.operation != nil).Clicked() {
				a.disconnectDatabase()
			}
		})
	})
}

func (a *App) saveDatabaseCopy(session *databaseSession) {
	session.exporting, session.discardCopy = true, false
	client, ctx, name := session.client, session.ctx, filepath.Base(session.config.File)
	go func() {
		destination, err := exportSQLiteCopy(ctx, client, name)
		a.update(func() {
			if a.database.session != session {
				return
			}
			session.exporting = false
			if err != nil {
				session.notice, session.failed = i18n.M("Could not save the database copy: %s", err), true
			} else if destination != "" {
				session.copyChanged = false
				session.notice, session.failed = i18n.M("Database copy saved."), false
			}
		})
	}()
}

func exportSQLiteCopy(ctx context.Context, client *database.Client, name string) (string, error) {
	dir, err := os.MkdirTemp("", "netdog-sqlite-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "copy.sqlite")
	if err := client.BackupSQLite(ctx, path); err != nil {
		return "", err
	}
	return mygo.Dialog.SaveCopy(path, name)
}
