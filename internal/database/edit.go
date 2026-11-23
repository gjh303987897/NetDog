package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	sqlite "github.com/ncruces/go-sqlite3"
	sqliteDriver "github.com/ncruces/go-sqlite3/driver"

	"netdog/internal/domain"
)

var (
	errRowReadOnly = errors.New("This row cannot be edited.")
	errRowChanged  = errors.New("The row has changed or no longer exists. Reload the table and try again.")
	errNoRowChange = errors.New("There are no changes to save.")
)

// EditValue distinguishes a database NULL from text, including an empty string.
type EditValue struct {
	Text string
	Null bool
}

type EditField struct {
	Index     int
	Column    Column
	Value     EditValue
	Multiline bool
}

type CellEdit struct {
	Index int
	Value EditValue
}

type rowEdits struct {
	client  *Client
	table   Object
	columns []Column
	rows    [][]editableValue
}

// EditableRow refers to a row from a table page, with the values seen on that
// page. Results from the free-form query editor never create these references.
type EditableRow struct {
	source *rowEdits
	index  int
}

func (e *rowEdits) capture(types []*sql.ColumnType, values []any, cells []Cell) {
	row := make([]editableValue, len(values))
	for i, col := range e.columns {
		if (col.Generated && !col.PrimaryKey) || cells[i].Binary || cells[i].Truncated {
			continue
		}
		row[i] = captureEditValue(e.client.config.Engine, types[i].DatabaseTypeName(), col.Type, values[i])
	}
	e.rows = append(e.rows, row)
}

func (r Result) EditableRow(index int) (EditableRow, bool) {
	if r.edits == nil || index < 0 || index >= len(r.edits.rows) {
		return EditableRow{}, false
	}
	row := r.edits.rows[index]
	hasKey, hasField := false, false
	for i, col := range r.edits.columns {
		if col.PrimaryKey {
			if row[i].kind == unsupportedValue || row[i].value.Null {
				return EditableRow{}, false
			}
			hasKey = true
		} else if row[i].kind != unsupportedValue {
			hasField = true
		}
	}
	return EditableRow{source: r.edits, index: index}, hasKey && hasField
}

func (r EditableRow) Fields() []EditField {
	if r.source == nil {
		return nil
	}
	values := r.source.rows[r.index]
	var fields []EditField
	for i, col := range r.source.columns {
		if !col.PrimaryKey && values[i].kind != unsupportedValue {
			fields = append(fields, EditField{Index: i, Column: col, Value: values[i].value, Multiline: values[i].kind == textValue})
		}
	}
	return fields
}

func (c *Client) UpdateRow(ctx context.Context, row EditableRow, edits []CellEdit) (err error) {
	if !c.config.AllowEdits || row.source == nil || row.source.client != c || row.source.table.View {
		return errRowReadOnly
	}
	source := row.source
	original := source.rows[row.index]
	engine := c.config.Engine
	keys, set, checked := []string{}, []string{}, []string{}
	keyArgs, assignments := []any{}, []any{}
	originals := []editableValue{}
	seen := make(map[int]bool)
	for _, edit := range edits {
		i := edit.Index
		if i < 0 || i >= len(original) || seen[i] || source.columns[i].PrimaryKey || original[i].kind == unsupportedValue {
			return errRowReadOnly
		}
		seen[i] = true
		if edit.Value == original[i].value {
			continue
		}
		if edit.Value.Null && !source.columns[i].Nullable {
			return errors.New("This column does not allow NULL.")
		}
		value, err := original[i].bind(engine, edit.Value)
		if err != nil {
			return err
		}
		name := c.quoteIdentifier(source.columns[i].Name)
		assignments = append(assignments, value)
		set = append(set, name+" = "+editPlaceholder(engine, len(assignments)))
		checked = append(checked, name)
		originals = append(originals, original[i])
	}
	if len(set) == 0 {
		return errNoRowChange
	}
	updateKeys := []string{}
	for i, col := range source.columns {
		if !col.PrimaryKey {
			continue
		}
		if original[i].value.Null || original[i].kind == unsupportedValue {
			return errRowReadOnly
		}
		value, err := original[i].bind(engine, original[i].value)
		if err != nil {
			return err
		}
		name := c.quoteIdentifier(col.Name)
		keyArgs = append(keyArgs, value)
		keys = append(keys, name+" = "+editPlaceholder(engine, len(keyArgs)))
		updateKeys = append(updateKeys, name+" = "+editPlaceholder(engine, len(assignments)+len(keyArgs)))
		checked = append(checked, name)
		originals = append(originals, original[i])
	}
	if len(keys) == 0 {
		return errRowReadOnly
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := c.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	options := &sql.TxOptions{}
	if engine == domain.SQLite {
		options.Isolation = sql.LevelSerializable // BEGIN IMMEDIATE in the SQLite driver.
		if err := setSQLiteAuthorizer(conn, sqliteRowWrite); err != nil {
			return err
		}
		defer func() {
			if restoreErr := setSQLiteAuthorizer(conn, sqliteReadOnly); restoreErr != nil {
				err = errors.Join(err, restoreErr)
			}
		}()
	}
	tx, err := conn.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if engine == domain.SQLite {
		if err := verifySQLiteEditTable(ctx, tx, source.table); err != nil {
			return err
		}
	}

	table := c.quoteIdentifier(source.table.Schema) + "." + c.quoteIdentifier(source.table.Name)
	selectTable, lock := table, ""
	switch engine {
	case domain.PostgreSQL, domain.MySQL, domain.MariaDB, domain.Oracle:
		lock = " FOR UPDATE"
	case domain.SQLServer:
		selectTable += " WITH (UPDLOCK, HOLDLOCK)"
	}
	selectRow := "SELECT " + strings.Join(checked, ", ") + " FROM " + selectTable + " WHERE " + strings.Join(keys, " AND ") + lock
	if err := verifyEditRow(ctx, tx, engine, selectRow, keyArgs, originals); err != nil {
		return err
	}
	if engine == domain.MySQL || engine == domain.MariaDB {
		// Inspect the engine after SELECT has taken the table's metadata lock.
		var supported int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
 WHERE table_schema=? AND table_name=? AND table_type='BASE TABLE' AND UPPER(engine)='INNODB'`,
			source.table.Schema, source.table.Name).Scan(&supported)
		if err != nil {
			return err
		}
		if supported != 1 {
			return errors.New("Row editing requires an InnoDB table.")
		}
	}
	statement := "UPDATE " + table + " SET " + strings.Join(set, ", ") + " WHERE " + strings.Join(updateKeys, " AND ")
	args := append(assignments, keyArgs...)
	count, err := updatedRowCount(ctx, tx, engine, statement, args)
	if err != nil {
		return err
	}
	if count != 1 {
		return errRowChanged
	}
	return tx.Commit()
}

func verifyEditRow(ctx context.Context, tx *sql.Tx, engine domain.DatabaseEngine, statement string, args []any, originals []editableValue) error {
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return errRowChanged
	}
	values, targets := make([]any, len(originals)), make([]any, len(originals))
	for i := range values {
		targets[i] = &values[i]
	}
	if err := rows.Scan(targets...); err != nil {
		return err
	}
	for i, value := range values {
		old := originals[i]
		now := captureEditValue(engine, old.dataType, "", value)
		if now.kind != old.kind || now.value != old.value {
			return errRowChanged
		}
	}
	if rows.Next() {
		return errRowChanged
	}
	return errors.Join(rows.Err(), rows.Close())
}

func editPlaceholder(engine domain.DatabaseEngine, position int) string {
	switch engine {
	case domain.PostgreSQL:
		return "$" + strconv.Itoa(position)
	case domain.Oracle:
		return ":" + strconv.Itoa(position)
	case domain.SQLServer:
		return "@p" + strconv.Itoa(position)
	default:
		return "?"
	}
}

func updatedRowCount(ctx context.Context, tx *sql.Tx, engine domain.DatabaseEngine, statement string, args []any) (int64, error) {
	if engine == domain.SQLServer {
		// @@ROWCOUNT counts the UPDATE itself, even with NOCOUNT or triggers.
		var count int64
		err := tx.QueryRowContext(ctx, statement+"; SELECT @@ROWCOUNT", args...).Scan(&count)
		return count, err
	}
	result, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func setSQLiteAuthorizer(conn *sql.Conn, authorize func(sqlite.AuthorizerActionCode, string, string, string, string) sqlite.AuthorizerReturnCode) error {
	return conn.Raw(func(raw any) error {
		driver, ok := raw.(sqliteDriver.Conn)
		if !ok {
			return fmt.Errorf("SQLite connection does not expose its authorizer")
		}
		return driver.Raw().SetAuthorizer(authorize)
	})
}

func sqliteRowWrite(action sqlite.AuthorizerActionCode, first, second, schema, source string) sqlite.AuthorizerReturnCode {
	// Foreign keys and existing table triggers may change other rows as part
	// of the update. Keep the console authorizer in place outside this transaction.
	if schema == "main" && (action == sqlite.AUTH_INSERT || action == sqlite.AUTH_UPDATE || action == sqlite.AUTH_DELETE) {
		return sqlite.AUTH_OK
	}
	return sqliteReadOnly(action, first, second, schema, source)
}

func verifySQLiteEditTable(ctx context.Context, tx *sql.Tx, table Object) error {
	statement := "PRAGMA main.table_list('" + strings.ReplaceAll(table.Name, "'", "''") + "')"
	var schema, name, kind string
	var cols, withoutRowID, strict int
	err := tx.QueryRowContext(ctx, statement).Scan(&schema, &name, &kind, &cols, &withoutRowID, &strict)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (schema != table.Schema || name != table.Name || kind != "table") {
		return errRowReadOnly
	}
	return err
}
