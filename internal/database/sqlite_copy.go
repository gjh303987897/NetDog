package database

import (
	"context"
	"errors"
	"path/filepath"

	sqliteDriver "github.com/ncruces/go-sqlite3/driver"

	"netdog/internal/domain"
)

// BackupSQLite writes a standalone snapshot, including pages still in the WAL.
func (c *Client) BackupSQLite(ctx context.Context, destination string) error {
	if c.config.Engine != domain.SQLite {
		return errors.New("Only SQLite databases can be saved as a copy here.")
	}
	path, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := c.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(raw any) error {
		sqlite := raw.(sqliteDriver.Conn).Raw()
		old := sqlite.SetInterrupt(ctx)
		defer sqlite.SetInterrupt(old)
		return sqlite.Backup("main", sqliteURI(path, "mode=rwc"))
	})
}
