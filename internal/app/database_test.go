package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func TestDatabaseEnginePickerRemovesDuckDB(t *testing.T) {
	for _, layout := range []struct {
		name     string
		width    int
		language string
	}{
		{"desktop", 1120, domain.LanguageEnglish},
		{"android", 340, domain.LanguageEnglish},
		{"ios", 380, domain.LanguageChinese},
		{"ipad", 1024, domain.LanguageChinese},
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
			if tt.HasText("DuckDB") {
				t.Fatal("the retired database engine is still in the picker")
			}
			click("Redis")
			if a.database.draft.Engine != domain.Redis {
				t.Fatal("the available Redis option did not select the engine")
			}
		})
	}
}

func TestDatabaseRetiredConnectionCanBeRemovedWithoutDeletingItsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "archive.duckdb")
	const contents = "legacy database file"
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.CloseAll)
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDatabaseConnections([]domain.DatabaseConnection{{ID: "legacy", Name: "Archive", Engine: "DuckDB", File: file}}); err != nil {
		t.Fatal(err)
	}
	a.Settings.Language = domain.LanguageChinese
	a.ApplyLanguage()
	tt := ui.NewTester(func(c *ui.Context) { a.databaseView(c, true) }, 380, 740)
	if !tt.HasText("DuckDB · "+file) || !tt.HasText("此数据库引擎已停止支持。") {
		t.Fatal("the retired connection is missing its file path or support status")
	}
	for _, action := range []string{"Connect", "Edit"} {
		if _, ok := tt.Find(a.T(action)); ok {
			t.Fatalf("the retired connection still offers %s", action)
		}
	}
	for _, action := range []string{"Delete", "Confirm deletion"} {
		if err := tt.Click(a.T(action)); err != nil {
			t.Fatal(err)
		}
	}
	if saved, err := s.LoadDatabaseConnections(); err != nil || len(saved) != 0 {
		t.Fatalf("the connection profile was not removed: %v, %v", saved, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != contents {
		t.Fatalf("deleting the profile affected the database file: %v", err)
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
