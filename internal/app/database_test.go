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
	"netdog/internal/theme"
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
	tt := ui.NewTester(func(c *ui.Context) { a.databaseView(c, theme.Colors(false), true) }, 380, 740)
	if !tt.HasText("DuckDB") || !tt.HasText(file) || !tt.HasText("此数据库引擎已停止支持。") {
		t.Fatal("the retired connection is missing its file path or support status")
	}
	if err := tt.Click(a.T("Actions for database %s", "Archive")); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find(a.T("Edit")); ok {
		t.Fatal("the retired connection still offers Edit")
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
			click("Manage databases")
			if layout.name == "desktop" {
				sqlite, sqliteOK := tt.Find("Open SQLite file")
				groups, groupsOK := tt.Find("Edit groups…")
				add, addOK := tt.Find("Add database")
				if !sqliteOK || !groupsOK || !addOK || groups.Y+groups.H/2 != add.Y+add.H/2 || sqlite.Y != add.Y {
					t.Fatalf("database actions do not share the header: sqlite=%+v groups=%+v add=%+v", sqlite, groups, add)
				}
			}
			click("Actions for database Example")
			click("Edit")
			if a.database.draft == nil || a.database.draft.ID != "fixture" {
				t.Fatal("row actions did not open the saved connection editor")
			}
			click("Cancel")
			click("Example")
			var session *databaseSession
			wait(func() bool {
				session = a.database.sessions[a.Active]
				return session != nil && session.client != nil
			})
			// The mobile picker supplies a private copy to the same session.
			if a.mobile != nil {
				a.stateMu.Lock()
				session.temporaryFile = path
				a.stateMu.Unlock()
				tt.Frame()
			}
			click("main.records")
			wait(func() bool { return session.object != nil })
			if !tt.HasText("Sample row") {
				t.Fatal("the browser did not display table data")
			}
			click("Table structure")
			if !tt.HasText("Primary key") {
				t.Fatal("table structure is not shown")
			}
			click("SQL query")
			click("Run query")
			wait(func() bool { return len(session.queryResult.Rows) > 0 })
			if !tt.HasText("Export CSV") {
				t.Fatal("query toolbar is missing")
			}
			click("Chart")
			if !tt.HasText("Row order · 0 to 1") {
				t.Fatal("numeric chart did not open")
			}
			// A second database and a terminal can be opened without
			// replacing the first connection or its result.
			a.stateMu.Lock()
			a.addSessionTab(domain.Session{ID: "shell", Title: "Existing shell", HostID: "local", Local: true})
			a.connectDatabase(domain.DatabaseConnection{Engine: domain.SQLite, File: path, Name: "Other database"}, "")
			other := a.database.sessions[a.Active]
			a.stateMu.Unlock()
			wait(func() bool { return other.client != nil })
			if tt.HasText("Row order · 0 to 1") || !tt.HasText("main.records") {
				t.Fatal("the second tab did not open its own database view")
			}
			pickSessionTab(t, tt, a, "Example")
			if !tt.HasText("Row order · 0 to 1") {
				t.Fatal("switching tabs lost the first query and chart")
			}
			pickSessionTab(t, tt, a, "Existing shell")
			if !tt.HasText("Connecting...") && a.mobile == nil {
				t.Fatal("the terminal tab was replaced by the database view")
			}
			pickSessionTab(t, tt, a, "Other database")
			click("Disconnect")
			saved, _, err := s.Load()
			if err != nil || len(saved.OpenTabs) != 1 || saved.OpenTabs[0].ID != "shell" {
				t.Fatalf("the vault should restore only the terminal tab: %v", err)
			}
			a.CloseSession("shell")
			tt.Frame()
			if !tt.HasText("Row order · 0 to 1") {
				t.Fatal("closing other sessions did not return to the original chart")
			}
			click("Back to results")
			click("Tables and views")
			click("main.records")
			wait(func() bool { return session.browse && session.operation == nil })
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
				return session.operation == nil && session.rowEdit == nil && len(session.result.Rows) == 1 && session.result.Rows[0][1].Null
			})
			if !tt.HasText("Row saved.") {
				t.Fatal("the row editor did not confirm the save")
			}
			switch layout.name {
			case "desktop":
				click("Close Example")
			case "ipad":
				tt.Key(ui.Super|ui.Shift, ui.KeyW)
				tt.Frame()
			case "ios":
				click("Close session")
			default:
				click("Disconnect")
			}
			if a.mobile != nil {
				if !tt.HasText("Close the edited SQLite copy?") {
					t.Fatal("closing the SQLite tab did not protect edited data")
				}
				click("Cancel")
				if _, err := os.Stat(path); err != nil || !tt.HasText("Row saved.") {
					t.Fatalf("canceling the close did not retain the SQLite copy and edits: %v", err)
				}
				click("Close session")
				click("Discard copy changes")
				wait(func() bool {
					_, err := os.Stat(path)
					return os.IsNotExist(err)
				})
			}
			if !tt.HasText("Example") {
				t.Fatal("the connection list did not return")
			}
		})
	}
}
