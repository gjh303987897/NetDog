package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/database"
	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestDatabaseEnginePickerDuckDBAvailability(t *testing.T) {
	for _, layout := range []struct {
		name        string
		width       int
		language    string
		unavailable string
	}{
		{"desktop", 1120, domain.LanguageEnglish, "DuckDB (not supported)"},
		{"android", 340, domain.LanguageEnglish, "DuckDB (not supported)"},
		{"ios", 380, domain.LanguageChinese, "DuckDB（暂不支持）"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			a := New()
			a.Settings.Language = layout.language
			a.ApplyLanguage()
			mobile := layout.name != "desktop"
			a.database.draft = &domain.DatabaseConnection{Engine: domain.PostgreSQL}
			tt := ui.NewTester(func(c *ui.Context) { a.databaseEditor(c, mobile) }, layout.width, 740)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}

			click("PostgreSQL")
			if !mobile && database.DuckDBAvailable {
				click("DuckDB")
				if a.database.draft.Engine != domain.DuckDB {
					t.Fatal("the supported DuckDB option did not select the engine")
				}
				return
			}

			row, ok := tt.Find(layout.unavailable)
			if !ok {
				t.Fatal("the unavailable DuckDB option is missing")
			}
			tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
			if a.database.draft.Engine != domain.PostgreSQL {
				t.Fatal("clicking the disabled DuckDB option changed the engine")
			}
			if !tt.HasText(layout.unavailable) {
				click("PostgreSQL")
			}
			click("Redis")
			if a.database.draft.Engine != domain.Redis {
				t.Fatal("the available Redis option did not select the engine")
			}
		})
	}
}

func TestDatabaseWorkspaceOnPhoneAndDesktop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE records(id INTEGER PRIMARY KEY, label TEXT); INSERT INTO records VALUES (1,'Sample row')`); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, layout := range []struct {
		name  string
		width int
	}{{"desktop", 1120}, {"android", 340}, {"ios", 380}, {"ipad", 1024}} {
		t.Run(layout.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "editable.db")
			if err := os.WriteFile(path, contents, 0600); err != nil {
				t.Fatal(err)
			}
			a := New()
			if layout.name != "desktop" {
				platform := layout.name
				if platform == "ipad" {
					platform = "ios"
				}
				a.MobileWindowOptions(platform)
			}
			a.Settings.Language = domain.LanguageEnglish
			a.Settings.UIStyle = domain.UIStyleClassic
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveDatabaseConnections([]domain.DatabaseConnection{{ID: "fixture", Name: "Example", Engine: domain.SQLite, File: path, AllowEdits: true}}); err != nil {
				t.Fatal(err)
			}
			defer a.CloseAll()
			tt := ui.NewTester(a.View, layout.width, 740)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			wait := func(ready func() bool) {
				t.Helper()
				deadline := time.Now().Add(3 * time.Second)
				for {
					a.stateMu.Lock()
					done := ready()
					a.stateMu.Unlock()
					if done {
						tt.Frame()
						return
					}
					if time.Now().After(deadline) {
						t.Fatal("database did not reach the expected state")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			click("Databases (Beta)")
			click("Connect")
			wait(func() bool { return a.database.session != nil && a.database.session.client != nil })
			click("main.records")
			wait(func() bool { return a.database.session.object != nil })
			if !tt.HasText("Sample row") {
				t.Fatal("the browser did not display table data")
			}
			click("Table structure")
			if !tt.HasText("Primary key") {
				t.Fatal("table structure is not shown")
			}
			click("SQL query")
			click("Run query")
			wait(func() bool { return len(a.database.session.queryResult.Rows) > 0 })
			if !tt.HasText("Export CSV") {
				t.Fatal("query toolbar is missing")
			}
			click("Chart")
			if !tt.HasText("Row order · 0 to 1") {
				t.Fatal("numeric chart did not open")
			}
			click("Back to results")
			click("Tables and views")
			click("main.records")
			wait(func() bool { return a.database.session.browse && a.database.session.operation == nil })
			cell, ok := tt.Find("Sample row")
			if !ok {
				t.Fatal("the record cell is missing")
			}
			tt.ClickAt(cell.X+cell.W/2, cell.Y+cell.H/2)
			tt.Frame()
			click("Edit row")
			click("Set NULL")
			click("Save changes")
			wait(func() bool {
				session := a.database.session
				return session.operation == nil && session.rowEdit == nil && len(session.result.Rows) == 1 && session.result.Rows[0][1].Null
			})
			if !tt.HasText("Row saved.") {
				t.Fatal("the row editor did not confirm the save")
			}
			click("Disconnect")
			if !tt.HasText("Example") {
				t.Fatal("the connection list did not return")
			}
		})
	}
}
