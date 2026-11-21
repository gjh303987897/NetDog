package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh/knownhosts"

	"netcatty/internal/domain"
	"netcatty/internal/testutil/sshtest"
	sshTransport "netcatty/internal/transport/ssh"
)

func TestSQLiteReadOnlyBrowseAndQuery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book ?#%.sqlite")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`CREATE TABLE "odd'table" (id INTEGER PRIMARY KEY, "first""name" TEXT NOT NULL, value BLOB)`,
		`WITH RECURSIVE nums(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM nums WHERE i<205) INSERT INTO "odd'table" SELECT i, CASE WHEN i=1 THEN '100%_yes' ELSE '100XYyes' END, CASE WHEN i=1 THEN x'CAFE' END FROM nums`,
		`CREATE VIEW summary AS SELECT id FROM "odd'table"`,
	} {
		if _, err := raw.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	client, err := Open(ctx, domain.DatabaseConnection{Engine: domain.SQLite, File: path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	objects, more, err := client.Objects(ctx)
	if err != nil || more || len(objects) != 2 || objects[0].Name != "odd'table" || !objects[1].View {
		t.Fatalf("objects: %+v, more=%v, error=%v", objects, more, err)
	}
	fields, err := client.Columns(ctx, objects[0])
	if err != nil || len(fields) != 3 || !fields[0].PrimaryKey || fields[1].Nullable || fields[1].Name != `first"name` {
		t.Fatalf("columns: %+v, %v", fields, err)
	}
	for _, page := range []struct {
		offset, count int
		more          bool
	}{{0, 100, true}, {100, 100, true}, {200, 5, false}} {
		result, err := client.Page(ctx, objects[0], fields, page.offset, Filter{})
		if err != nil || len(result.Rows) != page.count || result.More != page.more {
			t.Fatalf("page %d: got %d rows, more %v, err %v", page.offset, len(result.Rows), result.More, err)
		}
	}
	filtered, err := client.Page(ctx, objects[0], fields, 0, Filter{Column: fields[1].Name, Contains: "%_"})
	if err != nil || len(filtered.Rows) != 1 || !filtered.Rows[0][2].Binary || filtered.Rows[0][2].Text != "2" {
		t.Fatalf("filter: %+v, %v", filtered, err)
	}
	result, err := client.Query(ctx, `WITH x AS (SELECT '; keep me' AS txt) SELECT txt, NULL, printf('%.*c', 6000, '界') FROM x; -- ok`)
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].Text != "; keep me" || !result.Rows[0][1].Null || !result.Truncated {
		t.Fatalf("query: %+v, %v", result, err)
	}
	if _, err = client.Query(ctx, `SELECT 1; DELETE FROM "odd'table"`); !errors.Is(err, ErrQuery) {
		t.Fatalf("multiple statements: %v", err)
	}
	for _, query := range []string{`ATTACH ':memory:' AS side`, `CREATE TEMP TABLE temp_data (id int)`, `PRAGMA query_only=0`, `SELECT load_extension('file')`} {
		if _, err = client.query(ctx, 10, query); err == nil {
			t.Fatalf("SQLite accepted %q", query)
		}
	}
	cancelCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err = client.Query(cancelCtx, `WITH RECURSIVE loop(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM loop) SELECT sum(n) FROM loop`)
	if err == nil || cancelCtx.Err() == nil {
		t.Fatalf("expected a canceled SQLite query, got %v", err)
	}
	if _, err = client.Query(ctx, "SELECT 1"); err != nil {
		t.Fatalf("query after cancel: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("opening the SQLite workspace changed the file", err)
	}
}

func TestSQLiteRejectsMissingOrInvalidFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.db")
	if db, err := Open(t.Context(), domain.DatabaseConnection{Engine: domain.SQLite, File: missing}, nil); err == nil {
		db.Close()
		t.Fatal("missing SQLite file was opened")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only open created a file: %v", err)
	}
	if err := os.WriteFile(missing, []byte("not a sqlite database"), 0600); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(t.Context(), domain.DatabaseConnection{Engine: domain.SQLite, File: missing}, nil); err == nil {
		db.Close()
		t.Fatal("invalid SQLite file was opened")
	}
}

func TestReadQueryStatementBoundary(t *testing.T) {
	for _, tc := range []struct {
		engine    domain.DatabaseEngine
		statement string
		allowed   bool
	}{
		{domain.PostgreSQL, `/* outer /* inner */ body */ SELECT $$x;y$$, E'a\'b';`, true},
		{domain.SQLite, `SELECT [this;name], 'a''b';`, true},
		{domain.MySQL, "# leading comment\nSELECT `a;b`, 'a''b'; # trailing comment", true},
		{domain.MySQL, `SELECT '\\'; DELETE FROM data`, false},
		{domain.MariaDB, `SELECT 1; /*M! DELETE FROM data */`, false},
		{domain.MySQL, `/*!50000 SELECT 1 */`, false},
		{domain.MySQL, `SELECT name FROM info INTO OUTFILE 'data'`, false},
		{domain.PostgreSQL, `WITH x AS (DELETE FROM t RETURNING id) SELECT id FROM x`, false},
		{domain.PostgreSQL, `SELECT 1; SELECT 2`, false},
		{domain.SQLite, `/* comment only */`, false},
		{domain.Oracle, `SELECT q'[text; quote's]' FROM DUAL; -- trailing comment`, true},
		{domain.SQLServer, `WITH t AS (SELECT 1 AS [na]]me]) SELECT * FROM t UNION ALL SELECT 2`, true},
		{domain.SQLServer, `SELECT 1 SELECT 2`, false},
		{domain.SQLServer, `BEGIN TRANSACTION`, false},
		{domain.DuckDB, `SELECT [1, 2] AS arr`, true},
	} {
		if got := readStatement(tc.engine, tc.statement); got != tc.allowed {
			t.Errorf("%s %q: got %v, want %v", tc.engine, tc.statement, got, tc.allowed)
		}
	}
}

func TestResultCSV(t *testing.T) {
	result := Result{Columns: []string{"name", "=danger"}, Rows: [][]Cell{{{Text: "a,b"}, {Text: "-12"}}, {{Text: "=SUM(A1)", Truncated: true}, {Binary: true, Text: "11"}}}}
	var out bytes.Buffer
	if err := result.WriteCSV(&out); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 3 || rows[0][1] != "'=danger" || rows[1][0] != "a,b" || rows[1][1] != "-12" || rows[2][0] != "'=SUM(A1)…" || rows[2][1] != "[binary: 11 bytes]" {
		t.Fatalf("CSV: %+v, %v", rows, err)
	}
}

// The optional network fixtures are described in docs/features/databases.md.
func TestNetworkDatabaseFixtures(t *testing.T) {
	for _, engine := range []domain.DatabaseEngine{domain.PostgreSQL, domain.MySQL, domain.MariaDB} {
		t.Run(string(engine), func(t *testing.T) {
			address := os.Getenv("NETCATTY_TEST_" + strings.ToUpper(string(engine)))
			if address == "" {
				t.Skip("network database fixture is not configured")
			}
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				t.Fatal(err)
			}
			config := domain.DatabaseConnection{Engine: engine, Host: host, Port: port, Database: "netcatty_demo", Username: "netcatty_demo", Password: "fixture-password"}
			schema := "netcatty_demo"
			if engine == domain.PostgreSQL {
				config.Database = "postgres"
			}
			check := func(t *testing.T, config domain.DatabaseConnection, dial Dial) {
				client, err := Open(t.Context(), config, dial)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				objects, _, err := client.Objects(t.Context())
				if err != nil || len(objects) != 2 || objects[0].Name != "records" || !objects[1].View {
					t.Fatalf("objects: %+v, %v", objects, err)
				}
				columns, err := client.Columns(t.Context(), objects[0])
				if err != nil || len(columns) != 4 || !columns[0].PrimaryKey || columns[1].Nullable {
					t.Fatalf("columns: %+v, %v", columns, err)
				}
				page, err := client.Page(t.Context(), objects[0], columns, 0, Filter{Column: "name", Contains: "%_"})
				if err != nil || len(page.Rows) != 1 || page.Rows[0][1].Text != "100%_yes" || !page.Rows[0][2].Truncated || !page.Rows[0][3].Binary {
					t.Fatalf("filter: %d rows, error: %v", len(page.Rows), err)
				}
				if _, err := client.query(t.Context(), 1, "UPDATE "+schema+".records SET name='read-only'"); err == nil {
					t.Fatal("database allowed writes")
				}
				sleep := "SELECT SLEEP(3)"
				if engine == domain.PostgreSQL {
					sleep = "SELECT pg_sleep(3)"
				}
				ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
				defer cancel()
				start := time.Now()
				if _, err := client.Query(ctx, sleep); err == nil || time.Since(start) > 2*time.Second {
					t.Fatalf("cancel: %v after %v", err, time.Since(start))
				}
				if _, err := client.Query(t.Context(), "SELECT 1"); err != nil {
					t.Fatalf("query after cancel: %v", err)
				}
			}
			testDatabaseRoutes(t, config, check)
		})
	}
}

func testDatabaseRoutes(t *testing.T, config domain.DatabaseConnection, check func(*testing.T, domain.DatabaseConnection, Dial)) {
	t.Helper()
	t.Run("direct", func(t *testing.T) { check(t, config, nil) })
	t.Run("jump", func(t *testing.T) {
		address := config.Address()
		config.Host, config.JumpHostID = "db.internal", "final"
		final := sshtest.Start(t, "final", map[string]string{config.Address(): address})
		finalHost := final.Host
		finalHost.Hostname, finalHost.Port, finalHost.JumpHostID = "jump.internal", 22, "outer"
		sshAddress := func(host domain.Host) string { return net.JoinHostPort(host.Hostname, strconv.Itoa(host.Port)) }
		outer := sshtest.Start(t, "outer", map[string]string{sshAddress(finalHost): sshAddress(final.Host)})
		known := filepath.Join(t.TempDir(), "known_hosts")
		keys := knownhosts.Line([]string{sshAddress(outer.Host)}, outer.Key) + "\n" + knownhosts.Line([]string{sshAddress(finalHost)}, final.Key) + "\n"
		if err := os.WriteFile(known, []byte(keys), 0600); err != nil {
			t.Fatal(err)
		}
		tunnel, err := sshTransport.DialClientRouteWithApproval(t.Context(), []domain.Host{outer.Host, finalHost}, known, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tunnel.Close()
		check(t, config, tunnel.DialContext)
	})
}
