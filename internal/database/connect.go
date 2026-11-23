package database

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	sqlite "github.com/ncruces/go-sqlite3"
	sqliteDriver "github.com/ncruces/go-sqlite3/driver"

	"netdog/internal/domain"
)

const timeout = 15 * time.Second

type Dial func(context.Context, string, string) (net.Conn, error)

func (d Dial) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d(ctx, network, address)
}

type Client struct {
	db     *sql.DB
	config domain.DatabaseConnection
	data   documentBackend
}

func Open(ctx context.Context, config domain.DatabaseConnection, dial Dial) (*Client, error) {
	config, err := config.Normalize()
	if err != nil {
		return nil, err
	}
	if config.JumpHostID != "" && dial == nil {
		return nil, errors.New("database SSH route is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if !config.Engine.SQL() {
		var data documentBackend
		if config.Engine == domain.MongoDB {
			data, err = openMongo(ctx, config, dial)
		} else {
			data, err = openRedis(ctx, config, dial)
		}
		if err != nil {
			return nil, err
		}
		return &Client{config: config, data: data}, nil
	}
	var db *sql.DB
	switch config.Engine {
	case domain.SQLite:
		db, err = openSQLite(config.File, config.AllowEdits)
	case domain.DuckDB:
		db, err = openDuckDB(config.File, config.AllowEdits)
	case domain.Oracle:
		db, err = openOracle(config, dial)
	case domain.SQLServer:
		db, err = openSQLServer(config, dial)
	case domain.PostgreSQL:
		db, err = openPostgres(config, dial)
	case domain.MySQL, domain.MariaDB:
		params := mysql.NewConfig()
		params.User, params.Passwd, params.DBName = config.Username, config.Password, config.Database
		params.Net, params.Addr, params.Timeout = "tcp", config.Address(), timeout
		params.DialFunc = dial
		params.ClientFoundRows = config.AllowEdits
		if config.TLS {
			params.TLS = tlsConfig(config.Host)
		}
		params.AllowCleartextPasswords = config.TLS
		var connectorErr error
		connector, connectorErr := mysql.NewConnector(params)
		if connectorErr != nil {
			return nil, connectorErr
		}
		db = sql.OpenDB(connector)
	}
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Ping alone may succeed before SQLite has parsed the file header.
	if config.Engine == domain.SQLite {
		var count int
		if err = db.QueryRowContext(ctx, "SELECT count(*) FROM main.sqlite_schema").Scan(&count); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return &Client{db: db, config: config}, nil
}

func (c *Client) Close() error {
	if c.data != nil {
		return c.data.close()
	}
	return c.db.Close()
}

func tlsConfig(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

func openPostgres(config domain.DatabaseConnection, dial Dial) (*sql.DB, error) {
	// Parse a fixed baseline and set fields directly. Form data is never DSN syntax.
	params, err := pgx.ParseConfig("host=localhost port=5432 user=netdog dbname=netdog sslmode=disable passfile='' target_session_attrs=any sslnegotiation=postgres")
	if err != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(config.Port)
	params.Host, params.Port, params.User, params.Password, params.Database = config.Host, uint16(port), config.Username, config.Password, config.Database
	params.Fallbacks = nil
	params.RuntimeParams = map[string]string{"application_name": "NetDog", "standard_conforming_strings": "on", "default_transaction_read_only": "on", "statement_timeout": "15000"}
	if config.AllowEdits {
		params.RuntimeParams["default_transaction_read_only"] = "off"
	}
	params.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	params.ConnectTimeout = timeout
	params.MaxProtocolMessageBodyLen = 8 << 20
	if config.TLS {
		params.TLSConfig = tlsConfig(config.Host)
	}
	if dial != nil {
		// Resolve an internal name at the jump host and keep the original name for TLS.
		params.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
		params.DialFunc = withSSHDeadlines(dial).DialContext
	}
	return stdlib.OpenDB(*params), nil
}

func openSQLite(path string, editable bool) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SQLite requires a regular file")
	}
	query := "mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)"
	if editable {
		query = "mode=rw&_pragma=foreign_keys(1)&_pragma=trusted_schema(0)"
	}
	return sqliteDriver.Open(sqliteURI(absolute, query), func(conn *sqlite.Conn) error {
		conn.Limit(sqlite.LIMIT_LENGTH, 8<<20)
		conn.Limit(sqlite.LIMIT_ATTACHED, 0)
		return conn.SetAuthorizer(sqliteReadOnly)
	})
}

func sqliteURI(absolute, query string) string {
	absolute = filepath.ToSlash(absolute)
	uri := url.URL{Scheme: "file", Path: absolute, RawQuery: query}
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(absolute, "//") {
			// SQLite URI parsing strips an empty authority. Keep the UNC path intact.
			uri.Path = "//" + absolute
		} else {
			uri.Path = "/" + absolute
		}
	}
	return uri.String()
}

func sqliteReadOnly(action sqlite.AuthorizerActionCode, first, second, _, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AUTH_SELECT, sqlite.AUTH_READ, sqlite.AUTH_RECURSIVE, sqlite.AUTH_TRANSACTION:
		return sqlite.AUTH_OK
	case sqlite.AUTH_FUNCTION:
		if !strings.EqualFold(second, "load_extension") {
			return sqlite.AUTH_OK
		}
	case sqlite.AUTH_PRAGMA:
		if first == "table_xinfo" || first == "table_list" || first == "query_only" && second == "" {
			return sqlite.AUTH_OK
		}
	}
	return sqlite.AUTH_DENY
}

// SSH channels have no deadlines. pgx uses deadlines to interrupt blocked
// handshakes and reads. Expiring one discards the channel, allowing a redial.
type sshDeadlineConn struct {
	net.Conn
	mu          sync.Mutex
	read, write *time.Timer
	generation  [2]uint64
	closed      bool
}

func (c *sshDeadlineConn) SetDeadline(deadline time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setDeadline(0, deadline)
	c.setDeadline(1, deadline)
	return nil
}

func (c *sshDeadlineConn) SetReadDeadline(deadline time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setDeadline(0, deadline)
	return nil
}

func (c *sshDeadlineConn) SetWriteDeadline(deadline time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setDeadline(1, deadline)
	return nil
}

func (c *sshDeadlineConn) setDeadline(which int, deadline time.Time) {
	timer := &c.read
	if which == 1 {
		timer = &c.write
	}
	c.generation[which]++
	generation := c.generation[which]
	if *timer != nil {
		(*timer).Stop()
		*timer = nil
	}
	if !c.closed && !deadline.IsZero() {
		*timer = time.AfterFunc(time.Until(deadline), func() {
			c.mu.Lock()
			expired := !c.closed && generation == c.generation[which]
			if expired {
				c.stopDeadlines()
			}
			c.mu.Unlock()
			if expired {
				_ = c.Conn.Close()
			}
		})
	}
}

func (c *sshDeadlineConn) stopDeadlines() {
	c.closed = true
	c.setDeadline(0, time.Time{})
	c.setDeadline(1, time.Time{})
}

func (c *sshDeadlineConn) Close() error {
	c.mu.Lock()
	c.stopDeadlines()
	c.mu.Unlock()
	return c.Conn.Close()
}

func withSSHDeadlines(dial Dial) Dial {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &sshDeadlineConn{Conn: conn}, nil
	}
}
