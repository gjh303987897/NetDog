package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"netcatty/internal/domain"
)

const objectLimit = 2000

type Object struct {
	Schema string
	Name   string
	View   bool
}

func (o Object) DisplayName() string { return o.Schema + "." + o.Name }

type Column struct {
	Name       string
	Type       string
	Nullable   bool
	PrimaryKey bool
}

func (c *Client) Objects(ctx context.Context) (objects []Object, more bool, err error) {
	statement := `SELECT table_schema, table_name, table_type FROM information_schema.tables
 WHERE table_schema = DATABASE() AND table_type IN ('BASE TABLE','VIEW')`
	switch c.config.Engine {
	case domain.PostgreSQL:
		statement = `SELECT n.nspname, c.relname, CASE WHEN c.relkind IN ('v','m') THEN 'VIEW' ELSE 'BASE TABLE' END
  FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%'
  AND n.nspname NOT LIKE 'pg_temp_%' AND c.relkind IN ('r','p','v','m','f')
  AND pg_catalog.has_schema_privilege(n.oid,'USAGE') AND pg_catalog.has_table_privilege(c.oid,'SELECT')`
	case domain.SQLite:
		statement = `SELECT 'main', name, upper(type) FROM main.sqlite_schema WHERE type IN ('table','view') AND name NOT GLOB 'sqlite_*'`
	}
	statement += " ORDER BY 1, 2 LIMIT " + strconv.Itoa(objectLimit+1)
	err = c.read(ctx, func(_ context.Context, query func(string, ...any) (*sql.Rows, error)) error {
		rows, err := query(statement)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(objects) >= objectLimit {
				more = true
				break
			}
			var obj Object
			var kind string
			if err := rows.Scan(&obj.Schema, &obj.Name, &kind); err != nil {
				return err
			}
			obj.View = kind == "VIEW"
			objects = append(objects, obj)
		}
		return rows.Err()
	})
	return
}

func (c *Client) Columns(ctx context.Context, object Object) (columns []Column, err error) {
	statement := `SELECT column_name, column_type, is_nullable = 'YES', column_key = 'PRI'
 FROM information_schema.columns WHERE table_schema=? AND table_name=? ORDER BY ordinal_position`
	args := []any{object.Schema, object.Name}
	switch c.config.Engine {
	case domain.PostgreSQL:
		statement = `SELECT a.attname, pg_catalog.format_type(a.atttypid,a.atttypmod), NOT a.attnotnull,
  EXISTS (SELECT 1 FROM pg_catalog.pg_index i WHERE i.indrelid=c.oid AND i.indisprimary AND a.attnum=ANY(i.indkey))
  FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
  JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname=$1 AND c.relname=$2 AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`
	case domain.SQLite:
		statement = `PRAGMA main.table_xinfo('` + strings.ReplaceAll(object.Name, "'", "''") + `')`
		args = nil
	}
	err = c.read(ctx, func(_ context.Context, query func(string, ...any) (*sql.Rows, error)) error {
		rows, err := query(statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(columns) >= maxColumns {
				return ErrColumns
			}
			var col Column
			if c.config.Engine == domain.SQLite {
				var order, required, pk, hidden int
				var defaultValue sql.NullString
				if err := rows.Scan(&order, &col.Name, &col.Type, &required, &defaultValue, &pk, &hidden); err != nil {
					return err
				}
				if hidden == 1 {
					continue
				}
				col.Nullable, col.PrimaryKey = required == 0, pk > 0
			} else if err := rows.Scan(&col.Name, &col.Type, &col.Nullable, &col.PrimaryKey); err != nil {
				return err
			}
			columns = append(columns, col)
		}
		return rows.Err()
	})
	return
}

type Filter struct{ Column, Contains string }

func (c *Client) Page(ctx context.Context, object Object, columns []Column, offset int, filter Filter) (Result, error) {
	if len(columns) == 0 {
		return Result{}, errors.New("The selected table has no available columns.")
	}
	quote := c.quoteIdentifier
	names := make([]string, 0, len(columns))
	var order []string
	found := false
	for _, col := range columns {
		names = append(names, quote(col.Name))
		if col.Name == filter.Column {
			found = true
		}
		if col.PrimaryKey {
			order = append(order, quote(col.Name))
		}
	}
	statement := "SELECT " + strings.Join(names, ", ") + " FROM " + quote(object.Schema) + "." + quote(object.Name)
	var args []any
	if filter.Contains != "" && found {
		cast, bind := "TEXT", "?"
		switch c.config.Engine {
		case domain.PostgreSQL:
			bind = "$1"
		case domain.MySQL, domain.MariaDB:
			cast = "CHAR"
		}
		statement += " WHERE LOWER(CAST(" + quote(filter.Column) + " AS " + cast + ")) LIKE LOWER(" + bind + ") ESCAPE '!'"
		args = append(args, "%"+strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(filter.Contains)+"%")
	}
	if len(order) > 0 {
		statement += " ORDER BY " + strings.Join(order, ", ")
	}
	statement += fmt.Sprintf(" LIMIT %d OFFSET %d", PageSize+1, max(0, offset))
	return c.query(ctx, PageSize, statement, args...)
}

func (c *Client) quoteIdentifier(value string) string {
	quote := `"`
	if c.config.Engine == domain.MySQL || c.config.Engine == domain.MariaDB {
		quote = "`"
	}
	return quote + strings.ReplaceAll(value, quote, quote+quote) + quote
}
