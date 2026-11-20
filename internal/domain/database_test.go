package domain

import "testing"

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
