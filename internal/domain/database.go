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
)

type DatabaseConnection struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Engine     DatabaseEngine `json:"engine"`
	Host       string         `json:"host,omitempty"`
	Port       string         `json:"port,omitempty"`
	Database   string         `json:"database,omitempty"`
	Username   string         `json:"username,omitempty"`
	Password   string         `json:"password,omitempty"`
	TLS        bool           `json:"tls,omitempty"`
	JumpHostID string         `json:"jumpHostId,omitempty"`
	File       string         `json:"file,omitempty"`
}

func (engine DatabaseEngine) DefaultPort() string {
	switch engine {
	case PostgreSQL:
		return "5432"
	case MySQL, MariaDB:
		return "3306"
	default:
		return ""
	}
}

func (c DatabaseConnection) Address() string { return net.JoinHostPort(c.Host, c.Port) }

func (c DatabaseConnection) Normalize() (DatabaseConnection, error) {
	c.Name, c.Host, c.Port = strings.TrimSpace(c.Name), strings.TrimSpace(c.Host), strings.TrimSpace(c.Port)
	c.Database, c.Username = strings.TrimSpace(c.Database), strings.TrimSpace(c.Username)
	if c.Engine == SQLite {
		if strings.TrimSpace(c.File) == "" || strings.ContainsRune(c.File, 0) {
			return c, errors.New("Choose a SQLite database file.")
		}
		return DatabaseConnection{ID: c.ID, Name: c.Name, Engine: SQLite, File: c.File}, nil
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
	if c.Database == "" || c.Username == "" || strings.ContainsRune(c.Database+c.Username+c.Password, 0) {
		return c, errors.New("Enter a database name and username.")
	}
	if c.Name == "" {
		c.Name = c.Database
	}
	return c, nil
}
