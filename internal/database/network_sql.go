package database

import (
	"crypto/tls"
	"database/sql"
	"net/url"
	"strconv"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"
	oracle "github.com/sijms/go-ora/v2"

	"netcatty/internal/domain"
)

func openOracle(config domain.DatabaseConnection, dial Dial) (*sql.DB, error) {
	params := url.Values{"CONNECT TIMEOUT": {strconv.Itoa(int(timeout.Seconds()))}, "SSL VERIFY": {"TRUE"}}
	if config.TLS {
		params.Set("SSL", "TRUE")
	}
	address := url.URL{Scheme: "oracle", User: url.UserPassword(config.Username, config.Password), Host: config.Address(), Path: "/" + config.Database, RawQuery: params.Encode()}
	connector := oracle.NewConnector(address.String()).(*oracle.OracleConnector)
	if config.TLS {
		connector.WithTLSConfig(tlsConfig(config.Host))
	}
	if dial != nil {
		connector.Dialer(withSSHDeadlines(dial))
	}
	return sql.OpenDB(connector), nil
}

type sqlServerTunnel struct {
	Dial
	host string
}

func (t sqlServerTunnel) HostName() string { return t.host }

func openSQLServer(config domain.DatabaseConnection, dial Dial) (*sql.DB, error) {
	values := url.Values{"database": {config.Database}, "app name": {"Netcatty"}}
	if config.TLS {
		values.Set("encrypt", "true")
		values.Set("hostnameincertificate", config.Host)
	} else {
		values.Set("encrypt", "disable")
	}
	address := url.URL{Scheme: "sqlserver", User: url.UserPassword(config.Username, config.Password), Host: config.Address(), RawQuery: values.Encode()}
	params, err := msdsn.Parse(address.String())
	if err != nil {
		return nil, err
	}
	if config.TLS {
		params.TLSConfig.MinVersion = tls.VersionTLS12
	}
	connector := mssql.NewConnectorConfig(params)
	if dial != nil {
		connector.Dialer = sqlServerTunnel{Dial: withSSHDeadlines(dial), host: config.Host}
	}
	return sql.OpenDB(connector), nil
}
