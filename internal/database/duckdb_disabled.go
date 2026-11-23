//go:build !cgo || (!netdog_duckdb && !(((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) && !(windows && amd64))

package database

import (
	"database/sql"
	"errors"
)

const DuckDBAvailable = false

func openDuckDB(string, bool) (*sql.DB, error) {
	return nil, errors.New("DuckDB is unavailable in this build.")
}
