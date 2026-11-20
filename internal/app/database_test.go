package app

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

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
	for _, layout := range []struct {
		name  string
		width int
	}{{"desktop", 1120}, {"android", 340}, {"ios", 380}, {"ipad", 1024}} {
		t.Run(layout.name, func(t *testing.T) {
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
			if err := s.SaveDatabaseConnections([]domain.DatabaseConnection{{ID: "fixture", Name: "Example", Engine: domain.SQLite, File: path}}); err != nil {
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
			click("Databases")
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
			click("Disconnect")
			if !tt.HasText("Example") {
				t.Fatal("the connection list did not return")
			}
		})
	}
}
