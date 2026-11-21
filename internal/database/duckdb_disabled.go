//go:build !cgo || (!netcatty_duckdb && !(((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) && !(windows && amd64))

package database

import (
	"database/sql"
	"errors"
)

const DuckDBAvailable = false

func openDuckDB(string) (*sql.DB, error) {
	return nil, errors.New("DuckDB is unavailable in this build.")
}
