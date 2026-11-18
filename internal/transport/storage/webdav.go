package storage

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"netcatty/internal/domain"
)

const davProperties = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`

type webDAV struct {
	root               *url.URL
	username, password string
	http               *http.Client
}

func newWebDAV(connection domain.StorageConnection, client *http.Client) *webDAV {
	root, _ := url.Parse(connection.Endpoint)
	if !strings.HasSuffix(root.Path, "/") {
		root.Path += "/"
		if root.RawPath != "" {
			root.RawPath += "/"
		}
	}
	return &webDAV{root: root, username: connection.Username, password: connection.Password, http: client}
}

func (d *webDAV) Close() { d.http.CloseIdleConnections() }

func (d *webDAV) request(ctx context.Context, method, name string, body io.Reader, size int64, headers http.Header) (*http.Response, error) {
	target := *d.root
	relative := strings.TrimPrefix(name, "/")
	target.Path += relative
	if target.RawPath != "" {
		target.RawPath += (&url.URL{Path: relative}).EscapedPath()
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, errors.New("Could not create the WebDAV request.")
	}
	if headers != nil {
		request.Header = headers
	}
	if d.username != "" {
		request.SetBasicAuth(d.username, d.password)
	}
	if body != nil && size == 0 {
		request.Body = http.NoBody
	}
	if body != nil {
		request.ContentLength = size
	}
	response, err := d.http.Do(request)
	if err != nil {
		return nil, err
	}
	return response, nil
}

func davStatus(response *http.Response) error {
	if response.StatusCode >= 200 && response.StatusCode < 300 && response.StatusCode != http.StatusMultiStatus {
		return nil
	}
	switch response.StatusCode {
	case http.StatusNotFound:
		return os.ErrNotExist
	case http.StatusPreconditionFailed:
		return os.ErrExist
	}
	return fmt.Errorf("WebDAV returned HTTP %d (%s)", response.StatusCode, http.StatusText(response.StatusCode))
}

type davResource struct {
	Href     string `xml:"DAV: href"`
	PropStat []struct {
		Status string `xml:"DAV: status"`
		Prop   struct {
			Collection *struct{} `xml:"DAV: resourcetype>collection"`
			Size       string    `xml:"DAV: getcontentlength"`
			Modified   string    `xml:"DAV: getlastmodified"`
		} `xml:"DAV: prop"`
	} `xml:"DAV: propstat"`
}

func (d *webDAV) properties(ctx context.Context, name, depth string) ([]domain.FileEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	response, err := d.request(ctx, "PROPFIND", name, strings.NewReader(davProperties), int64(len(davProperties)),
		http.Header{"Depth": {depth}, "Content-Type": {"application/xml; charset=utf-8"}})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusMultiStatus {
		if err := davStatus(response); err != nil {
			return nil, err
		}
		return nil, errors.New("WebDAV did not return directory properties.")
	}
	const maxResponse = 16 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponse {
		return nil, errors.New("WebDAV directory response is too large.")
	}
	var multistatus struct {
		XMLName xml.Name      `xml:"DAV: multistatus"`
		Items   []davResource `xml:"DAV: response"`
	}
	if err := xml.Unmarshal(data, &multistatus); err != nil {
		return nil, errors.New("WebDAV returned invalid directory properties.")
	}
	entries := make([]domain.FileEntry, 0, len(multistatus.Items))
	collection := false
	seen := make(map[string]bool)
	for _, item := range multistatus.Items {
		if depth == "1" && !collection {
			self, ok := d.listEntry(response.Request.URL, name, "0", item)
			collection = ok && self.Mode.IsDir()
		}
		entry, ok := d.listEntry(response.Request.URL, name, depth, item)
		if ok && !seen[entry.Path] {
			seen[entry.Path] = true
			entries = append(entries, entry)
		}
	}
	if depth == "1" && !collection {
		return nil, errors.New("The WebDAV URL did not return an accessible collection.")
	}
	return entries, nil
}

func (d *webDAV) listEntry(requestURL *url.URL, current, depth string, item davResource) (domain.FileEntry, bool) {
	href, err := url.Parse(strings.TrimSpace(item.Href))
	if err != nil || href.Path == "" || href.User != nil {
		return domain.FileEntry{}, false
	}
	href = requestURL.ResolveReference(href)
	if href.Scheme != d.root.Scheme || !strings.EqualFold(href.Host, d.root.Host) ||
		strings.Contains(strings.ToLower(href.EscapedPath()), "%2f") {
		return domain.FileEntry{}, false
	}
	relative, ok := strings.CutPrefix(href.Path, d.root.Path)
	if !ok {
		return domain.FileEntry{}, false
	}
	name := ""
	switch depth {
	case "0":
		if strings.TrimSuffix(relative, "/") != strings.Trim(current, "/") {
			return domain.FileEntry{}, false
		}
		name = strings.TrimSuffix(relative, "/")
		name = name[strings.LastIndexByte(name, '/')+1:]
	case "1":
		child, found := strings.CutPrefix(relative, strings.TrimPrefix(current, "/"))
		name, ok = entryName(child)
		if !found || !ok {
			return domain.FileEntry{}, false
		}
	}
	entry := domain.FileEntry{Name: name, Path: "/" + strings.TrimSuffix(relative, "/")}
	found := false
	for _, status := range item.PropStat {
		parts := strings.Fields(status.Status)
		if len(parts) < 2 || parts[1] != "200" {
			continue
		}
		found = true
		if status.Prop.Collection != nil {
			entry.Mode |= os.ModeDir
		}
		if size, err := strconv.ParseInt(strings.TrimSpace(status.Prop.Size), 10, 64); err == nil && size >= 0 {
			entry.Size = size
		}
		if modified, err := http.ParseTime(strings.TrimSpace(status.Prop.Modified)); err == nil {
			entry.Modified = modified
		}
	}
	if entry.Mode.IsDir() && entry.Path != "/" {
		entry.Path += "/"
	}
	return entry, found
}

func (d *webDAV) List(ctx context.Context, directory string) ([]domain.FileEntry, error) {
	return d.properties(ctx, directory, "1")
}

func (d *webDAV) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	entries, err := d.properties(ctx, name, "0")
	if err != nil {
		return nil, err
	}
	if len(entries) != 1 {
		return nil, os.ErrNotExist
	}
	return fileInfo{entries[0]}, nil
}

func (d *webDAV) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	response, err := d.request(ctx, http.MethodGet, name, nil, 0, nil)
	if err != nil {
		return nil, err
	}
	if err := davStatus(response); err != nil {
		response.Body.Close()
		return nil, err
	}
	return response.Body, nil
}

func (d *webDAV) Upload(ctx context.Context, name string, body io.ReadSeeker, size int64) error {
	response, err := d.request(ctx, http.MethodPut, name, body, size, http.Header{"If-None-Match": {"*"}})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return davStatus(response)
}
