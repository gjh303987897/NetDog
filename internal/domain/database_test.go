package domain

import (
	"encoding/json"
	"testing"
)

func TestDatabaseConnectionNormalization(t *testing.T) {
	c, err := (DatabaseConnection{Engine: PostgreSQL, Host: " [2001:db8::1] ", Username: " demo ", Database: " inventory ", Password: " literal password "}).Normalize()
	if err != nil || c.Address() != "[2001:db8::1]:5432" || c.Name != "inventory" || c.Username != "demo" || c.Password != " literal password " {
		t.Fatalf("normalized profile: %+v, %v", c, err)
	}
	c, err = (DatabaseConnection{Engine: SQLite, File: "inventory.sqlite", Host: "discard", Password: "discard", TLS: true, JumpHostID: "discard"}).Normalize()
	if err != nil || c.Host != "" || c.Password != "" || c.TLS || c.JumpHostID != "" {
		t.Fatalf("SQLite profile retained server settings: %+v, %v", c, err)
	}
	for _, invalid := range []DatabaseConnection{
		{Engine: "unknown"}, {Engine: SQLite}, {Engine: MySQL, Host: "socket/path", Database: "db", Username: "a"}, {Engine: MariaDB, Host: "db", Port: "65536", Database: "db", Username: "a"},
	} {
		if _, err := invalid.Normalize(); err == nil {
			t.Fatalf("invalid profile accepted: %+v", invalid)
		}
	}
}

func TestDatabaseNewEngineProfiles(t *testing.T) {
	for _, tc := range []struct {
		config       DatabaseConnection
		port, db     string
		authDatabase string
	}{
		{DatabaseConnection{Engine: Oracle, Host: "oracle", Database: "FREEPDB1", Username: "reader"}, "1521", "FREEPDB1", ""},
		{DatabaseConnection{Engine: SQLServer, Host: "mssql", Database: "demo", Username: "reader"}, "1433", "demo", ""},
		{DatabaseConnection{Engine: MongoDB, Host: "mongo", Database: "demo", AuthDatabase: " admin "}, "27017", "demo", "admin"},
		{DatabaseConnection{Engine: Redis, Host: "redis", Password: "pass"}, "6379", "0", ""},
		{DatabaseConnection{Engine: Redis, Host: "redis", Database: "02", Username: "reader"}, "6379", "2", ""},
		{DatabaseConnection{Engine: DuckDB, File: "demo.duckdb", Host: "ignored", Password: "discard"}, "", "", ""},
	} {
		config, err := tc.config.Normalize()
		if err != nil || config.Engine != tc.config.Engine || config.Port != tc.port || config.Database != tc.db || config.AuthDatabase != tc.authDatabase || config.File != tc.config.File {
			t.Errorf("normalize %s: got %+v, %v", tc.config.Engine, config, err)
		}
		if tc.config.Engine.FileBased() && (config.Host != "" || config.Password != "") {
			t.Errorf("file profile retained server settings: %+v", config)
		}
	}
	for _, config := range []DatabaseConnection{
		{Engine: Redis, Host: "redis", Database: "-1"},
		{Engine: MongoDB, Host: "mongo", Database: "demo", Password: "missing username"},
		{Engine: DuckDB},
	} {
		if _, err := config.Normalize(); err == nil {
			t.Errorf("accepted invalid %s profile", config.Engine)
		}
	}
}

func TestDatabaseEditPreferenceNormalization(t *testing.T) {
	var legacy DatabaseConnection
	if err := json.Unmarshal([]byte(`{"engine":"SQLite","file":"existing.sqlite"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	config, err := legacy.Normalize()
	if err != nil || config.AllowEdits {
		t.Fatalf("existing profile is not read-only: %+v, %v", config, err)
	}
	legacy.AllowEdits = true
	config, err = legacy.Normalize()
	if err != nil || !config.AllowEdits {
		t.Fatalf("editing preference not retained for SQLite: %+v, %v", config, err)
	}
	config, err = (DatabaseConnection{Engine: Redis, Host: "cache", AllowEdits: true}).Normalize()
	if err != nil || config.AllowEdits {
		t.Fatalf("SQL row editing enabled for Redis: %+v, %v", config, err)
	}
}
