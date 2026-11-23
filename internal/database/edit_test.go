package database

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"netdog/internal/domain"
)

func TestSQLiteEditRowUsesCompositeKeyAndChecksConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "editable.sqlite")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	_, err = raw.Exec(`
PRAGMA journal_mode=WAL;
CREATE TABLE "odd'table"(
  tenant TEXT, id INTEGER, label TEXT, count INTEGER NOT NULL, bin BLOB,
  computed INTEGER GENERATED ALWAYS AS (count + 1), PRIMARY KEY(tenant, id)
);
INSERT INTO "odd'table"(tenant, id, label, count, bin) VALUES ('a', 1, 'Original', 5, x'00'), ('b', 1, 'Other', 6, x'11');
CREATE VIEW listing AS SELECT * FROM "odd'table";
CREATE TABLE no_key(label TEXT);
INSERT INTO no_key VALUES ('value');
`)
	if err != nil {
		t.Fatal(err)
	}
	config := domain.DatabaseConnection{Engine: domain.SQLite, File: path}
	ctx := t.Context()
	readOnly, err := Open(ctx, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { readOnly.Close() })
	table := Object{Schema: "main", Name: "odd'table"}
	page := func(c *Client, object Object) Result {
		t.Helper()
		cols, err := c.Columns(ctx, object)
		if err != nil {
			t.Fatal(err)
		}
		result, err := c.Page(ctx, object, cols, 0, Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if _, ok := page(readOnly, table).EditableRow(0); ok {
		t.Fatal("default read-only profile exposed the row editor")
	}
	config.AllowEdits = true
	client, err := Open(ctx, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	row, ok := page(client, table).EditableRow(0)
	if !ok {
		t.Fatal("the row with a composite primary key is not editable")
	}
	var names []string
	for _, field := range row.Fields() {
		names = append(names, field.Column.Name)
	}
	if !reflect.DeepEqual(names, []string{"label", "count"}) {
		t.Fatalf("editable columns: %v", names)
	}
	for _, object := range []Object{{Schema: "main", Name: "listing", View: true}, {Schema: "main", Name: "no_key"}} {
		if _, ok := page(client, object).EditableRow(0); ok {
			t.Fatalf("%s exposed the editor", object.Name)
		}
	}
	if fromQuery, err := client.Query(ctx, `SELECT label FROM "odd'table"`); err != nil {
		t.Fatal(err)
	} else if _, ok := fromQuery.EditableRow(0); ok {
		t.Fatal("query results exposed the editor")
	}

	edit := []CellEdit{{Index: 2, Value: EditValue{Text: "O'Brien\n你好"}}, {Index: 3, Value: EditValue{Text: "12"}}}
	if err := readOnly.UpdateRow(ctx, row, edit); !errors.Is(err, errRowReadOnly) {
		t.Fatalf("read-only client accepted an edit: %v", err)
	}
	if err := client.UpdateRow(ctx, row, []CellEdit{{Index: 3, Value: EditValue{Null: true}}}); err == nil {
		t.Fatal("a non-null column accepted NULL")
	}
	if err := client.UpdateRow(ctx, row, edit); err != nil {
		t.Fatal(err)
	}
	var label string
	var count, generated int
	if err := raw.QueryRow(`SELECT label, count, computed FROM "odd'table" WHERE tenant='a'`).Scan(&label, &count, &generated); err != nil ||
		label != edit[0].Value.Text || count != 12 || generated != 13 {
		t.Fatalf("updated row: %q, %d, %d, %v", label, count, generated, err)
	}
	if err := raw.QueryRow(`SELECT label FROM "odd'table" WHERE tenant='b'`).Scan(&label); err != nil || label != "Other" {
		t.Fatalf("second row changed: %q, %v", label, err)
	}
	if err := client.UpdateRow(ctx, row, []CellEdit{{Index: 2, Value: EditValue{Null: true}}}); !errors.Is(err, errRowChanged) {
		t.Fatalf("stale row edit did not conflict: %v", err)
	}
	row, _ = page(client, table).EditableRow(0)
	if err := client.UpdateRow(ctx, row, []CellEdit{{Index: 2, Value: EditValue{Null: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.query(ctx, 1, `UPDATE "odd'table" SET count=0 RETURNING count`); err == nil {
		t.Fatal("SQLite console connection retained write authorization")
	}
	copyPath := filepath.Join(t.TempDir(), "saved copy.sqlite")
	if err := client.BackupSQLite(ctx, copyPath); err != nil {
		t.Fatal(err)
	}
	copy, err := Open(ctx, domain.DatabaseConnection{Engine: domain.SQLite, File: copyPath}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	copied := page(copy, table)
	if len(copied.Rows) != 2 || !copied.Rows[0][2].Null || copied.Rows[0][3].Text != "12" {
		t.Fatalf("standalone backup did not include saved edits: %+v", copied.Rows)
	}
}

func TestDatabaseOracleEditBindsExactNumbers(t *testing.T) {
	for _, text := range []string{"-123456789012345678901234567890.12", "0.00000123", "120000", "0"} {
		number, err := bindOracleNumber(text)
		if err != nil {
			t.Fatal(err)
		}
		got, err := number.String()
		if err != nil || got != text {
			t.Errorf("binding number %s: %s, %v", text, got, err)
		}
	}
	if _, err := bindOracleNumber(strings.Repeat("9", 39)); err == nil {
		t.Fatal("accepted a number outside the supported precision")
	}
}

func TestDatabaseEditNetworkFixtures(t *testing.T) {
	tests := []struct {
		engine           domain.DatabaseEngine
		database, schema string
	}{
		{domain.PostgreSQL, "postgres", "netdog_demo"},
		{domain.MySQL, "netdog_demo", "netdog_demo"},
		{domain.MariaDB, "netdog_demo", "netdog_demo"},
		{domain.Oracle, "FREEPDB1", "NETDOG_EDITOR"},
		{domain.SQLServer, "netdog_demo", "dbo"},
	}
	for _, tt := range tests {
		t.Run(string(tt.engine), func(t *testing.T) {
			config := fixtureDatabase(t, "EDIT_"+strings.ToUpper(strings.ReplaceAll(string(tt.engine), " ", "")), domain.DatabaseConnection{
				Engine: tt.engine, Database: tt.database, Username: "netdog_editor", Password: "fixture-password", AllowEdits: true,
			})
			testDatabaseRoutes(t, config, func(t *testing.T, config domain.DatabaseConnection, dial Dial) {
				ctx := t.Context()
				client, err := Open(ctx, config, dial)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				table := Object{Schema: tt.schema, Name: "netdog_edit"}
				if tt.engine == domain.Oracle {
					table.Name = "NETDOG_EDIT"
				}
				columns, err := client.Columns(ctx, table)
				if err != nil {
					t.Fatal(err)
				}
				page := func() EditableRow {
					t.Helper()
					result, err := client.Page(ctx, table, columns, 0, Filter{})
					if err != nil {
						t.Fatal(err)
					}
					row, ok := result.EditableRow(0)
					if !ok || len(result.Rows) != 1 || result.Rows[0][0].Text != "1" {
						t.Fatal("the fixture must have exactly one editable row with id 1")
					}
					return row
				}
				row := page()
				fields := row.Fields()
				index := slices.IndexFunc(fields, func(field EditField) bool { return strings.EqualFold(field.Column.Name, "label") })
				if index < 0 {
					t.Fatal("the label is not editable")
				}
				field := fields[index]
				changed := EditValue{Text: "NetDog's updated label"}
				if changed == field.Value {
					changed.Text = "NetDog's updated label 2"
				}
				change := []CellEdit{{Index: field.Index, Value: changed}}
				if err := client.UpdateRow(ctx, row, change); err != nil {
					t.Fatal(err)
				}
				updated := page()
				got := updated.Fields()[index].Value
				if err := client.UpdateRow(ctx, updated, []CellEdit{{Index: field.Index, Value: field.Value}}); err != nil {
					t.Fatal(err)
				}
				if got != changed {
					t.Fatalf("saved label: %+v", got)
				}
			})
		})
	}
}
