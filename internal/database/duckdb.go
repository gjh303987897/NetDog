//go:build cgo && (netdog_duckdb || (((linux && !android) || (darwin && !ios)) && (amd64 || arm64)) || (windows && amd64))

package database

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/duckdb/duckdb-go/v2"
)

const DuckDBAvailable = true

func openDuckDB(path string, editable bool) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// The driver uses the raw path before '?' and parses the suffix as a URL.
	// Reject separators that could change or hide the read-only options.
	if strings.ContainsAny(absolute, "?#%") {
		return nil, errors.New("DuckDB paths cannot contain ?, # or %.")
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("DuckDB requires a regular file.")
	}
	options := url.Values{
		"access_mode":                  {"READ_ONLY"},
		"enable_external_access":       {"false"},
		"autoinstall_known_extensions": {"false"},
		"autoload_known_extensions":    {"false"},
		"allow_unsigned_extensions":    {"false"},
		"lock_configuration":           {"true"},
		"threads":                      {"2"},
		"memory_limit":                 {"128MB"},
		"max_temp_directory_size":      {"0B"},
	}
	if editable {
		options.Set("access_mode", "READ_WRITE")
	}
	return sql.Open("duckdb", filepath.ToSlash(absolute)+"?"+options.Encode())
}
