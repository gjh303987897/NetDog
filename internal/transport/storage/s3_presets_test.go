package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"netcatty/internal/domain"
)

func TestS3PresetRequests(t *testing.T) {
	for _, test := range []struct {
		provider                              domain.S3Provider
		region, endpoint, host, prefix, guard string
	}{
		{domain.S3MinIO, "us-east-1", "https://minio.example", "minio.example", "/example-1250000000", "If-None-Match"},
		{domain.S3R2, "auto", "", "00112233445566778899aabbccddeeff.r2.cloudflarestorage.com", "/example-1250000000", "If-None-Match"},
		{domain.S3OSS, "cn-hangzhou", "", "example-1250000000.oss-cn-hangzhou.aliyuncs.com", "", "X-Oss-Forbid-Overwrite"},
		{domain.S3OSS, "cn-hangzhou", "https://files.example", "files.example", "", "X-Oss-Forbid-Overwrite"},
		{domain.S3COS, "ap-guangzhou", "", "example-1250000000.cos.ap-guangzhou.myqcloud.com", "", "X-Cos-Forbid-Overwrite"},
	} {
		t.Run(test.host, func(t *testing.T) {
			var puts atomic.Int32
			var versioned atomic.Bool
			var denyVersionCheck atomic.Bool
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				scope := "/" + test.region + "/s3/aws4_request"
				if test.provider == domain.S3OSS {
					scope = "/" + test.region + "/oss/aliyun_v4_request"
				}
				if r.Host != test.host || !strings.Contains(r.Header.Get("Authorization"), scope) {
					t.Errorf("wrong S3 target or signing scope: host %q", r.Host)
				}
				query := r.URL.Query()
				switch {
				case r.Method == http.MethodGet && query.Get("list-type") == "2":
					io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>notes.txt</Key><Size>5</Size></Contents></ListBucketResult>`)
				case r.Method == http.MethodGet && r.URL.Path == test.prefix+"/notes.txt":
					io.WriteString(w, "hello")
				case r.Method == http.MethodGet && query.Has("versioning"):
					if denyVersionCheck.Load() {
						w.WriteHeader(http.StatusForbidden)
						io.WriteString(w, `<Error><Code>AccessDenied</Code></Error>`)
						return
					}
					status := ""
					if versioned.Load() {
						status = "<Status>Enabled</Status>"
					}
					io.WriteString(w, `<VersioningConfiguration>`+status+`</VersioningConfiguration>`)
				case r.Method == http.MethodPut && (r.URL.Path == test.prefix+"/notes.txt" || r.URL.Path == test.prefix+"/new.txt"):
					puts.Add(1)
					wantHeader := "true"
					if test.guard == "If-None-Match" {
						wantHeader = "*"
					}
					if r.Header.Get(test.guard) != wantHeader || test.guard != "If-None-Match" && r.Header.Get("If-None-Match") != "" {
						t.Error("wrong upload collision guard")
						w.WriteHeader(http.StatusBadRequest)
					} else if r.URL.Path == test.prefix+"/new.txt" {
						if data, err := io.ReadAll(r.Body); err != nil || string(data) != "new" {
							t.Error("missing upload data", err)
						}
						w.WriteHeader(http.StatusOK)
					} else if test.guard == "If-None-Match" {
						w.WriteHeader(http.StatusPreconditionFailed)
					} else {
						w.WriteHeader(http.StatusConflict)
						io.WriteString(w, `<Error><Code>FileAlreadyExists</Code></Error>`)
					}
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			httpClient := server.Client()
			original := httpClient.Transport
			testURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			httpClient.Transport = presetTransport(func(r *http.Request) (*http.Response, error) {
				local := r.Clone(r.Context())
				local.Host = r.URL.Host
				local.URL.Host = testURL.Host
				return original.RoundTrip(local)
			})
			client, err := newClient(domain.StorageConnection{Protocol: domain.StorageS3, S3Provider: test.provider,
				Endpoint: test.endpoint, Region: test.region, PathStyle: true, R2AccountID: "00112233445566778899aabbccddeeff",
				Bucket: "example-1250000000", AccessKey: "key", SecretKey: "secret"}, httpClient)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			ctx := context.Background()
			entries, err := client.List(ctx, "/")
			if err != nil || len(entries) != 1 || entries[0].Path != "/notes.txt" {
				t.Fatal("listing failed", err)
			}
			checkDownload(t, client, "/notes.txt")
			if err := client.Upload(ctx, "/new.txt", strings.NewReader("new"), 3); err != nil {
				t.Fatal("upload of a new key failed", err)
			}
			if err := client.Upload(ctx, "/notes.txt", strings.NewReader("new"), 3); !errors.Is(err, os.ErrExist) {
				t.Fatal("upload collision was not reported", err)
			}
			if test.guard != "If-None-Match" {
				versioned.Store(true)
				if err := client.Upload(ctx, "/notes.txt", strings.NewReader("new"), 3); err == nil || puts.Load() != 2 {
					t.Fatal("sent an unsafe upload to a versioned bucket", err)
				}
				denyVersionCheck.Store(true)
				if err := client.Upload(ctx, "/notes.txt", strings.NewReader("new"), 3); err == nil || puts.Load() != 2 {
					t.Fatal("uploaded without verifying versioning status", err)
				}
			}
		})
	}
}

type presetTransport func(*http.Request) (*http.Response, error)

func (f presetTransport) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }
