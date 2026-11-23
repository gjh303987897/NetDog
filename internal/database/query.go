package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"netdog/internal/domain"
)

const (
	PageSize       = 100
	maxRows        = 1000
	maxResultBytes = 2 << 20
	maxCellBytes   = 4096
	maxColumns     = 256
)

var (
	ErrQuery   = errors.New("Enter a single read-only SELECT query.")
	ErrColumns = errors.New("The result has too many columns.")
)

type Cell struct {
	Text      string
	Null      bool
	Binary    bool
	Truncated bool
}

type Result struct {
	Columns   []string
	Rows      [][]Cell
	Truncated bool
	More      bool
	ValueType string
	TTLMillis int64
	edits     *rowEdits
}

func (c *Client) Query(ctx context.Context, statement string) (Result, error) {
	end := len(statement)
	if !c.config.Engine.SQL() || !scanReadStatement(c.config.Engine, statement, &end) {
		return Result{}, ErrQuery
	}
	if c.config.Engine == domain.Oracle {
		statement = statement[:end]
	}
	return c.query(ctx, maxRows, statement)
}

func (c *Client) read(ctx context.Context, fn func(context.Context, func(string, ...any) (*sql.Rows, error)) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	writableDuckDB := c.config.Engine == domain.DuckDB && c.config.AllowEdits
	if c.config.Engine.FileBased() && !writableDuckDB {
		return fn(ctx, func(s string, args ...any) (*sql.Rows, error) { return c.db.QueryContext(ctx, s, args...) })
	}
	oracle := c.config.Engine == domain.Oracle
	nativeReadOnly := !oracle && c.config.Engine != domain.SQLServer && !writableDuckDB
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: nativeReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if oracle {
		if _, err := tx.ExecContext(ctx, "SET TRANSACTION READ ONLY"); err != nil {
			return err
		}
	}
	return fn(ctx, func(s string, args ...any) (*sql.Rows, error) { return tx.QueryContext(ctx, s, args...) })
}

func (c *Client) query(ctx context.Context, limit int, statement string, args ...any) (result Result, err error) {
	return c.queryRows(ctx, limit, nil, statement, args...)
}

func (c *Client) queryRows(ctx context.Context, limit int, edits *rowEdits, statement string, args ...any) (result Result, err error) {
	result.edits = edits
	err = c.read(ctx, func(_ context.Context, query func(string, ...any) (*sql.Rows, error)) error {
		rows, err := query(statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		result.Columns, err = rows.Columns()
		if err != nil {
			return err
		}
		if len(result.Columns) > maxColumns {
			return ErrColumns
		}
		types, err := rows.ColumnTypes()
		if err != nil {
			return err
		}
		for i := range result.Columns {
			result.Columns[i], _ = trimCell(result.Columns[i])
		}
		values, dest := make([]any, len(result.Columns)), make([]any, len(result.Columns))
		for i := range values {
			dest[i] = &values[i]
		}
		size := 0
		for rows.Next() {
			if len(result.Rows) >= limit {
				result.More = true
				break
			}
			if err = rows.Scan(dest...); err != nil {
				return err
			}
			row := make([]Cell, len(values))
			for i, v := range values {
				row[i] = makeCell(v, types[i].DatabaseTypeName())
				if row[i].Truncated {
					result.Truncated = true
				}
				size += len(row[i].Text) + 32
			}
			if size > maxResultBytes {
				result.More = true
				break
			}
			result.Rows = append(result.Rows, row)
			if edits != nil {
				edits.capture(types, values, row)
			}
		}
		// Return Close errors as well as iteration errors. Some drivers drain the
		// result on Close, which can be interrupted by the same query deadline.
		return errors.Join(rows.Err(), rows.Close())
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func makeCell(v any, dataType string) Cell {
	var text string
	switch v := v.(type) {
	case nil:
		return Cell{Null: true}
	case []byte:
		switch dataType {
		case "BYTEA", "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB", "BINARY", "VARBINARY", "BIT", "GEOMETRY", "RAW", "LONG RAW", "IMAGE", "ROWVERSION", "":
			return Cell{Binary: true, Text: strconv.Itoa(len(v))}
		}
		part := v
		if len(part) > maxCellBytes {
			part = part[:maxCellBytes+1]
		}
		text = string(part)
	case time.Time:
		text = v.Format(time.RFC3339Nano)
	case string:
		text = v
	default:
		text = fmt.Sprint(v)
	}
	text, truncated := trimCell(text)
	return Cell{Text: text, Truncated: truncated}
}

func trimCell(s string) (string, bool) {
	truncated := len(s) > maxCellBytes
	if truncated {
		end := maxCellBytes
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = s[:end]
	}
	return strings.ToValidUTF8(s, "�"), truncated
}
