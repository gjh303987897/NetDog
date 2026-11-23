package domain

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

type DatabaseEngine string

const (
	PostgreSQL DatabaseEngine = "PostgreSQL"
	MySQL      DatabaseEngine = "MySQL"
	MariaDB    DatabaseEngine = "MariaDB"
	SQLite     DatabaseEngine = "SQLite"
	DuckDB     DatabaseEngine = "DuckDB"
	Oracle     DatabaseEngine = "Oracle"
	SQLServer  DatabaseEngine = "SQL Server"
	MongoDB    DatabaseEngine = "MongoDB"
	Redis      DatabaseEngine = "Redis"
)

type DatabaseConnection struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Engine       DatabaseEngine `json:"engine"`
	Host         string         `json:"host,omitempty"`
	Port         string         `json:"port,omitempty"`
	Database     string         `json:"database,omitempty"`
	AuthDatabase string         `json:"authDatabase,omitempty"`
	Username     string         `json:"username,omitempty"`
	Password     string         `json:"password,omitempty"`
	TLS          bool           `json:"tls,omitempty"`
	JumpHostID   string         `json:"jumpHostId,omitempty"`
	File         string         `json:"file,omitempty"`
	AllowEdits   bool           `json:"allowEdits,omitempty"`
}

func (engine DatabaseEngine) DefaultPort() string {
	switch engine {
	case PostgreSQL:
		return "5432"
	case MySQL, MariaDB:
		return "3306"
	case Oracle:
		return "1521"
	case SQLServer:
		return "1433"
	case MongoDB:
		return "27017"
	case Redis:
		return "6379"
	default:
		return ""
	}
}

func (engine DatabaseEngine) FileBased() bool { return engine == SQLite || engine == DuckDB }

func (engine DatabaseEngine) SQL() bool { return engine != MongoDB && engine != Redis }

func (c DatabaseConnection) Address() string { return net.JoinHostPort(c.Host, c.Port) }

func (c DatabaseConnection) Normalize() (DatabaseConnection, error) {
	c.Name, c.Host, c.Port = strings.TrimSpace(c.Name), strings.TrimSpace(c.Host), strings.TrimSpace(c.Port)
	c.Database, c.Username = strings.TrimSpace(c.Database), strings.TrimSpace(c.Username)
	if c.Engine.FileBased() {
		if strings.TrimSpace(c.File) == "" || strings.ContainsRune(c.File, 0) {
			if c.Engine == DuckDB {
				return c, errors.New("Choose a DuckDB database file.")
			}
			return c, errors.New("Choose a SQLite database file.")
		}
		return DatabaseConnection{ID: c.ID, Name: c.Name, Engine: c.Engine, File: c.File, AllowEdits: c.AllowEdits}, nil
	}
	if c.Engine.DefaultPort() == "" {
		return c, errors.New("Choose a database engine.")
	}
	c.File = ""
	if strings.HasPrefix(c.Host, "[") && strings.HasSuffix(c.Host, "]") {
		c.Host = c.Host[1 : len(c.Host)-1]
	}
	if c.Host == "" || strings.ContainsAny(c.Host, " ,/\\\x00\t\r\n") || (strings.Contains(c.Host, ":") && net.ParseIP(c.Host) == nil) {
		return c, errors.New("Enter a valid database server address.")
	}
	if c.Port == "" {
		c.Port = c.Engine.DefaultPort()
	}
	port, err := strconv.Atoi(c.Port)
	if err != nil || port < 1 || port > 65535 {
		return c, errors.New("Database port must be between 1 and 65535.")
	}
	c.Port = strconv.Itoa(port)
	if strings.ContainsRune(c.Database+c.Username+c.Password+c.AuthDatabase, 0) {
		return c, errors.New("Database connection fields cannot contain NUL characters.")
	}
	if c.Engine != MongoDB {
		c.AuthDatabase = ""
	}
	if !c.Engine.SQL() {
		c.AllowEdits = false
	}
	switch c.Engine {
	case Redis:
		if c.Database == "" {
			c.Database = "0"
		}
		index, err := strconv.ParseUint(c.Database, 10, 31)
		if err != nil {
			return c, errors.New("Enter a non-negative Redis database index.")
		}
		c.Database = strconv.FormatUint(index, 10)
	case MongoDB:
		c.AuthDatabase = strings.TrimSpace(c.AuthDatabase)
		if c.Database == "" {
			return c, errors.New("Enter a database name.")
		}
		if c.Username == "" && c.Password != "" {
			return c, errors.New("Enter a username when using a MongoDB password.")
		}
	default:
		if c.Database == "" || c.Username == "" {
			return c, errors.New("Enter a database name and username.")
		}
	}
	if c.Name == "" {
		c.Name = c.Database
		if c.Engine == Redis {
			c.Name = c.Address() + " / " + c.Database
		}
	}
	return c, nil
}
