package database

import (
	"errors"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func fixtureDatabase(t *testing.T, name string, config domain.DatabaseConnection) domain.DatabaseConnection {
	t.Helper()
	address := os.Getenv("NETCATTY_TEST_" + name)
	if address == "" {
		t.Skip("network database fixture is not configured")
	}
	var err error
	config.Host, config.Port, err = net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestDatabaseRedisFixture(t *testing.T) {
	config := fixtureDatabase(t, "REDIS", domain.DatabaseConnection{
		Engine: domain.Redis, Username: "netcatty_demo", Password: "fixture-password",
	})
	testDatabaseRoutes(t, config, func(t *testing.T, config domain.DatabaseConnection, dial Dial) {
		const key = "fixture:[exact]*"
		client, err := Open(t.Context(), config, dial)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		keys, more, err := client.SearchObjects(t.Context(), "[exact]*")
		if err != nil || more || len(keys) != 1 || keys[0].Name != key {
			t.Fatalf("key search: %v, %v, %v", keys, more, err)
		}
		result, err := client.Page(t.Context(), keys[0], nil, 0, Filter{})
		if err != nil || result.ValueType != "string" || result.TTLMillis <= 0 || len(result.Rows) != 1 || result.Rows[0][0].Text != "hello" {
			t.Fatalf("Redis value: %+v, %v", result, err)
		}
		result, err = client.Page(t.Context(), Object{Name: "fixture:list"}, nil, 1, Filter{})
		if err != nil || result.ValueType != "list" || result.TTLMillis != -1 || len(result.Rows) != 1 || result.Rows[0][1].Text != "world" {
			t.Fatalf("Redis list: %+v, %v", result, err)
		}
		if _, err := client.Query(t.Context(), "SELECT 1"); !errors.Is(err, ErrQuery) {
			t.Fatalf("unexpected raw query result: %v", err)
		}
	})
}

func TestDatabaseMongoFixture(t *testing.T) {
	config := fixtureDatabase(t, "MONGODB", domain.DatabaseConnection{
		Engine: domain.MongoDB, Database: "netcatty_demo", AuthDatabase: "admin", Username: "netcatty_demo", Password: "fixture-password",
	})
	testDatabaseRoutes(t, config, func(t *testing.T, config domain.DatabaseConnection, dial Dial) {
		client, err := Open(t.Context(), config, dial)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		objects, more, err := client.Objects(t.Context())
		if err != nil || more || !slices.Contains(objects, Object{Name: "records"}) {
			t.Fatalf("collections: %v, %v, %v", objects, more, err)
		}
		result, err := client.Page(t.Context(), Object{Name: "records"}, nil, 0, Filter{Contains: `{"name":"hello"}`})
		if err != nil || len(result.Rows) != 1 || !strings.Contains(result.Rows[0][1].Text, `"name": "hello"`) {
			t.Fatalf("find: %v, %v", result.Rows, err)
		}
		if _, err := client.Query(t.Context(), "SELECT 1"); !errors.Is(err, ErrQuery) {
			t.Fatalf("unexpected raw query result: %v", err)
		}
	})
}

func TestMongoFilterAcceptsLiteralValues(t *testing.T) {
	filter, err := mongoFilter(`{"name":"$test","data.id":{"$oid":"5f93b4f7aaec7debbd806b98"}}`)
	if err != nil || len(filter) != 2 {
		t.Fatalf("literal filter: %v, %v", filter, err)
	}
	for _, input := range []string{`[]`, `{"name": { "$ne": "item"}}`, `{"$or":[]}`, `{"field":null,"field":null}`, `{"id":1} {"id":2}`} {
		if _, err := mongoFilter(input); !errors.Is(err, errMongoFilter) {
			t.Errorf("accepted non-filter input %s", input)
		}
	}
}

func TestDatabaseMoreSQLFixtures(t *testing.T) {
	for _, tc := range []struct {
		env, database, schema, name, sample string
		engine                              domain.DatabaseEngine
	}{
		{"ORACLE", "FREEPDB1", "NETCATTY_DEMO", "RECORDS", "SELECT 1 FROM DUAL;", domain.Oracle},
		{"SQLSERVER", "netcatty_demo", "dbo", "records", "SELECT 1;", domain.SQLServer},
	} {
		t.Run(tc.env, func(t *testing.T) {
			config := fixtureDatabase(t, tc.env, domain.DatabaseConnection{
				Engine: tc.engine, Database: tc.database, Username: "netcatty_demo", Password: "fixture-password",
			})
			testDatabaseRoutes(t, config, func(t *testing.T, config domain.DatabaseConnection, dial Dial) {
				client, err := Open(t.Context(), config, dial)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				object := Object{Schema: tc.schema, Name: tc.name}
				objects, _, err := client.Objects(t.Context())
				if err != nil || !slices.Contains(objects, object) {
					t.Fatalf("table %v missing: %v", object, err)
				}
				cols, err := client.Columns(t.Context(), object)
				if err != nil || len(cols) < 2 || !cols[0].PrimaryKey {
					t.Fatalf("columns: %v, %v", cols, err)
				}
				rows, err := client.Page(t.Context(), object, cols, 0, Filter{Column: cols[1].Name, Contains: "%_"})
				if err != nil || len(rows.Rows) != 1 || rows.Rows[0][1].Text != "100%_yes" {
					t.Fatalf("filter: %v, %v", rows.Rows, err)
				}
				result, err := client.Query(t.Context(), tc.sample)
				if err != nil || len(result.Rows) != 1 {
					t.Fatalf("query: %v, %v", result.Rows, err)
				}
			})
		})
	}
}
