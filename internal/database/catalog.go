package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"netdog/internal/domain"
)

const objectLimit = 2000

type Object struct {
	Schema string
	Name   string
	View   bool
}

func (o Object) DisplayName() string {
	if o.Schema == "" {
		return strings.ToValidUTF8(o.Name, "�")
	}
	return o.Schema + "." + o.Name
}

type Column struct {
	Name       string
	Type       string
	Nullable   bool
	PrimaryKey bool
	Generated  bool
}

func (c *Client) Objects(ctx context.Context) (objects []Object, more bool, err error) {
	return c.SearchObjects(ctx, "")
}

func (c *Client) SearchObjects(ctx context.Context, search string) (objects []Object, more bool, err error) {
	if c.data != nil {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return c.data.objects(ctx, search)
	}
	statement := `SELECT table_schema, table_name, table_type FROM information_schema.tables
 WHERE table_schema = DATABASE() AND table_type IN ('BASE TABLE','VIEW')`
	limit := " LIMIT " + strconv.Itoa(objectLimit+1)
	switch c.config.Engine {
	case domain.PostgreSQL:
		statement = `SELECT n.nspname, c.relname, CASE WHEN c.relkind IN ('v','m') THEN 'VIEW' ELSE 'BASE TABLE' END
  FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_toast%'
  AND n.nspname NOT LIKE 'pg_temp_%' AND c.relkind IN ('r','p','v','m','f')
  AND pg_catalog.has_schema_privilege(n.oid,'USAGE') AND pg_catalog.has_table_privilege(c.oid,'SELECT')`
	case domain.SQLite:
		statement = `SELECT 'main', name, upper(type) FROM main.sqlite_schema WHERE type IN ('table','view') AND name NOT GLOB 'sqlite_*'`
	case domain.DuckDB:
		statement = `SELECT table_schema, table_name, table_type FROM information_schema.tables
 WHERE table_catalog = current_database() AND table_type IN ('BASE TABLE','VIEW')`
	case domain.Oracle:
		statement = `SELECT owner, table_name, 'BASE TABLE' FROM all_tables WHERE owner NOT IN ('SYS','SYSTEM')
 UNION ALL SELECT owner, view_name, 'VIEW' FROM all_views WHERE owner NOT IN ('SYS','SYSTEM')`
		limit = " FETCH FIRST " + strconv.Itoa(objectLimit+1) + " ROWS ONLY"
	case domain.SQLServer:
		statement = `SELECT s.name, o.name, CASE WHEN o.type = 'V' THEN 'VIEW' ELSE 'BASE TABLE' END
 FROM sys.objects o JOIN sys.schemas s ON s.schema_id = o.schema_id
 WHERE o.type IN ('U','V') AND o.is_ms_shipped = 0 AND HAS_PERMS_BY_NAME(QUOTENAME(s.name)+'.'+QUOTENAME(o.name), 'OBJECT', 'SELECT') = 1`
		limit = " OFFSET 0 ROWS FETCH NEXT " + strconv.Itoa(objectLimit+1) + " ROWS ONLY"
	}
	statement += " ORDER BY 1, 2" + limit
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
	if c.data != nil {
		return nil, nil
	}
	statement := `SELECT c.column_name, c.column_type, c.is_nullable = 'YES',
 EXISTS (SELECT 1 FROM information_schema.key_column_usage k WHERE k.table_schema=c.table_schema
 AND k.table_name=c.table_name AND k.column_name=c.column_name AND k.constraint_name='PRIMARY'),
 (LOWER(c.extra) REGEXP 'auto_increment|virtual|stored|persistent')
 FROM information_schema.columns c WHERE c.table_schema=? AND c.table_name=? ORDER BY c.ordinal_position`
	args := []any{object.Schema, object.Name}
	switch c.config.Engine {
	case domain.PostgreSQL:
		statement = `SELECT a.attname, pg_catalog.format_type(a.atttypid,a.atttypmod), NOT a.attnotnull,
 EXISTS (SELECT 1 FROM pg_catalog.pg_constraint p WHERE p.conrelid=c.oid AND p.contype='p' AND a.attnum=ANY(p.conkey)),
 (COALESCE(to_jsonb(a)->>'attgenerated','') <> '' OR COALESCE(to_jsonb(a)->>'attidentity','') <> '')
  FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
  JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname=$1 AND c.relname=$2 AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`
	case domain.SQLite:
		statement = `PRAGMA main.table_xinfo('` + strings.ReplaceAll(object.Name, "'", "''") + `')`
		args = nil
	case domain.DuckDB:
		statement = `SELECT c.column_name, c.data_type, c.is_nullable = 'YES',
 EXISTS (SELECT 1 FROM information_schema.table_constraints t JOIN information_schema.key_column_usage k
 ON k.constraint_catalog=t.constraint_catalog AND k.constraint_schema=t.constraint_schema AND k.constraint_name=t.constraint_name
 AND k.table_catalog=t.table_catalog AND k.table_schema=t.table_schema AND k.table_name=t.table_name
 WHERE t.constraint_type='PRIMARY KEY' AND c.table_catalog=k.table_catalog AND c.table_schema=k.table_schema
 AND c.table_name=k.table_name AND c.column_name=k.column_name),
 COALESCE(c.is_generated='ALWAYS', false)
 FROM information_schema.columns c WHERE c.table_catalog=current_database() AND c.table_schema=? AND c.table_name=? ORDER BY c.ordinal_position`
	case domain.Oracle:
		statement = `SELECT c.column_name, c.data_type, CASE WHEN c.nullable='Y' THEN 1 ELSE 0 END,
 CASE WHEN EXISTS (SELECT 1 FROM all_constraints p JOIN all_cons_columns k
 ON k.owner=p.owner AND k.constraint_name=p.constraint_name AND k.table_name=p.table_name
 WHERE p.constraint_type='P' AND p.status='ENABLED' AND k.owner=c.owner AND k.table_name=c.table_name AND k.column_name=c.column_name) THEN 1 ELSE 0 END,
 CASE WHEN c.virtual_column='YES' OR c.identity_column='YES' THEN 1 ELSE 0 END
 FROM all_tab_cols c WHERE c.owner=:1 AND c.table_name=:2 AND (c.hidden_column='NO' OR c.user_generated='YES')
 ORDER BY c.column_id`
	case domain.SQLServer:
		statement = `SELECT c.name, TYPE_NAME(c.user_type_id), c.is_nullable,
 CAST(CASE WHEN EXISTS (SELECT 1 FROM sys.indexes i JOIN sys.index_columns k
 ON i.object_id=k.object_id AND i.index_id=k.index_id
 WHERE i.object_id=c.object_id AND i.is_primary_key=1 AND k.column_id=c.column_id AND k.key_ordinal>0) THEN 1 ELSE 0 END AS bit),
 CAST(CASE WHEN c.is_computed=1 OR c.is_identity=1 OR c.system_type_id=189 THEN 1 ELSE 0 END AS bit)
 FROM sys.columns c JOIN sys.objects o ON o.object_id=c.object_id JOIN sys.schemas s ON s.schema_id=o.schema_id
 WHERE s.name=@p1 AND o.name=@p2 ORDER BY c.column_id`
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
				col.Nullable, col.PrimaryKey, col.Generated = required == 0, pk > 0, hidden != 0
			} else if err := rows.Scan(&col.Name, &col.Type, &col.Nullable, &col.PrimaryKey, &col.Generated); err != nil {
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
	if c.data != nil {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return c.data.page(ctx, object, max(0, offset), filter)
	}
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
		escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
		switch c.config.Engine {
		case domain.PostgreSQL:
			bind = "$1"
		case domain.MySQL, domain.MariaDB:
			cast = "CHAR"
		case domain.DuckDB:
			cast = "VARCHAR"
		case domain.Oracle:
			cast, bind = "VARCHAR2(4000)", ":1"
		case domain.SQLServer:
			cast, bind = "NVARCHAR(MAX)", "@p1"
			escape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_", "[", "![")
		}
		statement += " WHERE LOWER(CAST(" + quote(filter.Column) + " AS " + cast + ")) LIKE LOWER(" + bind + ") ESCAPE '!'"
		args = append(args, "%"+escape.Replace(filter.Contains)+"%")
	}
	if len(order) > 0 {
		statement += " ORDER BY " + strings.Join(order, ", ")
	} else if c.config.Engine == domain.SQLServer {
		statement += " ORDER BY (SELECT NULL)"
	}
	switch c.config.Engine {
	case domain.Oracle, domain.SQLServer:
		statement += fmt.Sprintf(" OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", max(0, offset), PageSize+1)
	default:
		statement += fmt.Sprintf(" LIMIT %d OFFSET %d", PageSize+1, max(0, offset))
	}
	var edit *rowEdits
	if c.config.AllowEdits && !object.View {
		for _, column := range columns {
			if column.PrimaryKey {
				edit = &rowEdits{client: c, table: object, columns: slices.Clone(columns)}
				break
			}
		}
	}
	return c.queryRows(ctx, PageSize, edit, statement, args...)
}

func (c *Client) quoteIdentifier(value string) string {
	quote := `"`
	if c.config.Engine == domain.MySQL || c.config.Engine == domain.MariaDB {
		quote = "`"
	} else if c.config.Engine == domain.SQLServer {
		return "[" + strings.ReplaceAll(value, "]", "]]") + "]"
	}
	return quote + strings.ReplaceAll(value, quote, quote+quote) + quote
}
