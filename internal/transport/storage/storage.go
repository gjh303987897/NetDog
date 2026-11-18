// Package storage implements the built-in remote file providers.
package storage

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"netcatty/internal/domain"
)

const metadataTimeout = 30 * time.Second

type Client interface {
	List(context.Context, string) ([]domain.FileEntry, error)
	Stat(context.Context, string) (os.FileInfo, error)
	Open(context.Context, string) (io.ReadCloser, error)
	Upload(context.Context, string, io.ReadSeeker, int64) error
	Close()
}

func New(ctx context.Context, connection domain.StorageConnection) (Client, error) {
	if connection.Protocol == domain.StorageSMB {
		connection, err := connection.Normalize()
		if err != nil {
			return nil, err
		}
		return newSMB(ctx, connection)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = metadataTimeout
	client := &http.Client{Transport: transport}
	provider, err := newClient(connection, client)
	if err != nil {
		transport.CloseIdleConnections()
	}
	return provider, err
}

func newClient(connection domain.StorageConnection, client *http.Client) (Client, error) {
	connection, err := connection.Normalize()
	if err != nil {
		return nil, err
	}
	// Do not replay a signed or authenticated request at a redirect target.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if connection.Protocol == domain.StorageWebDAV {
		return newWebDAV(connection, client), nil
	}
	target, err := connection.ResolveS3Endpoint()
	if err != nil {
		return nil, err
	}
	if connection.S3Provider == domain.S3OSS {
		return newOSS(connection, target, client), nil
	}
	return newS3(connection, target, client), nil
}

// The browser uses a leading slash for its root, and a trailing slash for
// directories. This keeps an S3 object and a prefix of the same name distinct.
func entryName(relative string) (string, bool) {
	name := strings.TrimSuffix(relative, "/")
	return name, name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00\r\n")
}

type objectListing struct {
	prefix  string
	entries []domain.FileEntry
	seen    map[string]bool
}

func (l *objectListing) add(key string, entry domain.FileEntry) {
	child, ok := strings.CutPrefix(key, l.prefix)
	name, valid := entryName(child)
	if !ok || !valid || strings.HasSuffix(key, "/") != entry.Mode.IsDir() || l.seen[key] {
		return
	}
	l.seen[key] = true
	entry.Name, entry.Path = name, "/"+key
	l.entries = append(l.entries, entry)
}

type fileInfo struct{ domain.FileEntry }

func (f fileInfo) Name() string       { return f.FileEntry.Name }
func (f fileInfo) Size() int64        { return f.FileEntry.Size }
func (f fileInfo) Mode() os.FileMode  { return f.FileEntry.Mode }
func (f fileInfo) ModTime() time.Time { return f.FileEntry.Modified }
func (f fileInfo) IsDir() bool        { return f.FileEntry.Mode.IsDir() }
func (f fileInfo) Sys() any           { return nil }
