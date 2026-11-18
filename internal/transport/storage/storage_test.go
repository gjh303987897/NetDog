package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func TestWebDAVBrowseAndTransfers(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "alice" || password != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "PROPFIND" && r.URL.Path == "/dav/" && r.Header.Get("Depth") == "1":
			w.WriteHeader(http.StatusMultiStatus)
			io.WriteString(w, `<multistatus xmlns="DAV:">
<response><href>/dav/</href><propstat><prop><resourcetype><collection/></resourcetype></prop><status>HTTP/1.1 200 OK</status></propstat></response>
<response><href>/dav/images/</href><propstat><prop><resourcetype><collection/></resourcetype></prop><status>HTTP/1.1 200 OK</status></propstat></response>
<response><href>/dav/notes%20%2B.md</href><propstat><prop><getcontentlength>5</getcontentlength></prop><status>HTTP/1.1 200 OK</status></propstat></response>
<response><href>https://elsewhere.invalid/dav/leak</href><propstat><prop/><status>HTTP/1.1 200 OK</status></propstat></response>
<response><href>/dav/escaped%2Fpath</href><propstat><prop/><status>HTTP/1.1 200 OK</status></propstat></response>
</multistatus>`)
		case r.Method == http.MethodGet && r.URL.Path == "/dav/notes +.md":
			io.WriteString(w, "hello")
		case r.Method == http.MethodPut && r.URL.Path == "/dav/notes +.md" && r.Header.Get("If-None-Match") == "*":
			w.WriteHeader(http.StatusPreconditionFailed)
		case r.Method == http.MethodPut && r.URL.Path == "/dav/new.txt" && r.Header.Get("If-None-Match") == "*":
			if body, err := io.ReadAll(r.Body); string(body) != "new" || err != nil {
				t.Error("missing upload data", err)
			}
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := newClient(domain.StorageConnection{Protocol: domain.StorageWebDAV, Endpoint: server.URL + "/dav", Username: "alice", Password: "secret"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	entries, err := client.List(ctx, "/")
	if err != nil || len(entries) != 2 || !entries[0].Mode.IsDir() || entries[0].Path != "/images/" || entries[1].Name != "notes +.md" || entries[1].Size != 5 {
		t.Fatalf("unexpected directory listing: %v, %v", entries, err)
	}
	checkDownload(t, client, "/notes +.md")
	if err := client.Upload(ctx, "/notes +.md", strings.NewReader("new"), 3); !errors.Is(err, os.ErrExist) {
		t.Fatal("existing file did not return a conflict", err)
	}
	if err := client.Upload(ctx, "/new.txt", strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
}

func TestS3SignedPaginatedListingAndTransfers(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=test-key/") || r.Header.Get("X-Amz-Security-Token") != "temporary-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		query := r.URL.Query()
		const namespace = `xmlns="http://s3.amazonaws.com/doc/2006-03-01/"`
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/bucket" && query.Get("list-type") == "2" && query.Get("delimiter") == "/":
			if query.Get("continuation-token") == "" {
				io.WriteString(w, `<ListBucketResult `+namespace+`><EncodingType>url</EncodingType><IsTruncated>true</IsTruncated><NextContinuationToken>page-2</NextContinuationToken><CommonPrefixes><Prefix>docs%2F</Prefix></CommonPrefixes><Contents><Key>docs</Key><Size>4</Size></Contents></ListBucketResult>`)
			} else if query.Get("continuation-token") == "page-2" {
				io.WriteString(w, `<ListBucketResult `+namespace+`><EncodingType>url</EncodingType><IsTruncated>false</IsTruncated><Contents><Key>a%20%2B.txt</Key><Size>5</Size></Contents></ListBucketResult>`)
			} else {
				t.Error("wrong continuation token")
				w.WriteHeader(http.StatusBadRequest)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/bucket/a +.txt":
			io.WriteString(w, "hello")
		case r.Method == http.MethodPut && r.URL.Path == "/bucket/a +.txt" && r.Header.Get("If-None-Match") == "*":
			w.WriteHeader(http.StatusPreconditionFailed)
		case r.Method == http.MethodPut && r.URL.Path == "/bucket/new.txt" && r.Header.Get("If-None-Match") == "*":
			if body, err := io.ReadAll(r.Body); string(body) != "new" || err != nil {
				t.Error("missing upload data", err)
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := newClient(domain.StorageConnection{Protocol: domain.StorageS3, Endpoint: server.URL, Bucket: "bucket", PathStyle: true, AccessKey: "test-key", SecretKey: "secret", SessionToken: "temporary-token"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx := context.Background()
	entries, err := client.List(ctx, "/")
	if err != nil || len(entries) != 3 || entries[0].Path != "/docs/" || entries[1].Path != "/docs" || entries[2].Path != "/a +.txt" {
		t.Fatalf("unexpected S3 results: %v, %v", entries, err)
	}
	checkDownload(t, client, "/a +.txt")
	if err := client.Upload(ctx, "/a +.txt", strings.NewReader("new"), 3); !errors.Is(err, os.ErrExist) {
		t.Fatal("existing object did not return a conflict", err)
	}
	if err := client.Upload(ctx, "/new.txt", strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
}

func checkDownload(t *testing.T, client Client, name string) {
	t.Helper()
	body, err := client.Open(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if data, err := io.ReadAll(body); string(data) != "hello" || err != nil {
		t.Fatalf("download = %q, %v", data, err)
	}
}
