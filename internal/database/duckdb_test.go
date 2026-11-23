//go:build cgo && (netdog_duckdb || (((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) || (windows && amd64))

package database

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/domain"
)

func TestDuckDBBrowseAndReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book with spaces.duckdb")
	db, err := sql.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE records (id INTEGER PRIMARY KEY, label VARCHAR, bytes BLOB);
 INSERT INTO records SELECT i, CASE WHEN i=1 THEN '100%_yes' ELSE '100XYyes' END, BLOB 'xy' FROM range(1,206) t(i);
 CREATE VIEW summary AS SELECT id FROM records`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(t.Context(), domain.DatabaseConnection{Engine: domain.DuckDB, File: path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	objects, more, err := c.Objects(t.Context())
	if err != nil || more || len(objects) != 2 || objects[0].Name != "records" || !objects[1].View {
		t.Fatalf("objects: %v, %v, %v", objects, more, err)
	}
	columns, err := c.Columns(t.Context(), objects[0])
	if err != nil || len(columns) != 3 || !columns[0].PrimaryKey {
		t.Fatalf("columns: %v, %v", columns, err)
	}
	result, err := c.Page(t.Context(), objects[0], columns, 100, Filter{})
	if err != nil || len(result.Rows) != 100 || !result.More || result.Rows[0][0].Text != "101" {
		t.Fatalf("pagination: %d rows, more=%v, err=%v", len(result.Rows), result.More, err)
	}
	result, err = c.Page(t.Context(), objects[0], columns, 0, Filter{Column: "label", Contains: "%_"})
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].Text != "1" || !result.Rows[0][2].Binary {
		t.Fatalf("filtered rows: %v, %v", result.Rows, err)
	}
	result, err = c.Query(t.Context(), `SELECT count(*) FROM summary;`)
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].Text != "205" {
		t.Fatalf("query: %v, %v", result.Rows, err)
	}
	for _, statement := range []string{
		`CREATE TABLE write_test(i int)`, `SET enable_external_access=true`, `ATTACH ':memory:' AS other`,
	} {
		if _, err := c.db.ExecContext(t.Context(), statement); err == nil {
			t.Errorf("DuckDB read-only connection allowed %q", statement)
		}
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("opening the workspace changed the DuckDB file", err)
	}
}

func TestDuckDBEditRowPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "editable.duckdb")
	db, err := sql.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE records (id INTEGER PRIMARY KEY, label VARCHAR, price DECIMAL(20, 2));
 INSERT INTO records VALUES (1, 'original', 5.00), (2, 'other', 6.00);`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("create fixture: %v, %v", err, closeErr)
	}
	config := domain.DatabaseConnection{Engine: domain.DuckDB, File: path, AllowEdits: true}
	client, err := Open(t.Context(), config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	object := Object{Schema: "main", Name: "records"}
	cols, err := client.Columns(t.Context(), object)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.Page(t.Context(), object, cols, 0, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	row, ok := page.EditableRow(0)
	if !ok || len(row.Fields()) != 2 {
		t.Fatalf("editable fields: %+v", row.Fields())
	}
	edits := []CellEdit{
		{Index: 1, Value: EditValue{Text: "revised"}},
		{Index: 2, Value: EditValue{Text: "123456789012345678.12"}},
	}
	if err := client.UpdateRow(t.Context(), row, edits); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	config.AllowEdits = false
	reader, err := Open(t.Context(), config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	result, err := reader.Query(t.Context(), `SELECT label, CAST(price AS VARCHAR) FROM records ORDER BY id`)
	if err != nil || len(result.Rows) != 2 || result.Rows[0][0].Text != "revised" ||
		result.Rows[0][1].Text != edits[1].Value.Text || result.Rows[1][0].Text != "other" {
		t.Fatalf("persisted rows: %+v, %v", result.Rows, err)
	}
}
