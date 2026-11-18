package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"

	"netcatty/internal/domain"
)

type ossStorage struct {
	bucket *string
	client *oss.Client
	http   *http.Client
}

func newOSS(connection domain.StorageConnection, target domain.S3Target, httpClient *http.Client) *ossStorage {
	config := oss.LoadDefaultConfig().WithRegion(target.Region).WithEndpoint(target.Endpoint).
		WithUseCName(target.BucketBound).WithHttpClient(httpClient).
		WithCredentialsProvider(credentials.NewStaticCredentialsProvider(connection.AccessKey, connection.SecretKey, connection.SessionToken))
	return &ossStorage{bucket: oss.Ptr(connection.Bucket), client: oss.NewClient(config), http: httpClient}
}

func (s *ossStorage) Close() { s.http.CloseIdleConnections() }

func ossError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var service *oss.ServiceError
	if errors.As(err, &service) {
		switch {
		case service.Code == "FileAlreadyExists" || service.StatusCode == http.StatusPreconditionFailed:
			return os.ErrExist
		case service.StatusCode == http.StatusNotFound:
			return os.ErrNotExist
		default:
			return fmt.Errorf("OSS returned HTTP %d (%s)", service.StatusCode, http.StatusText(service.StatusCode))
		}
	}
	return errors.New("The OSS request failed. Check the endpoint, region, and network connection.")
}

func (s *ossStorage) List(ctx context.Context, directory string) ([]domain.FileEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	listing := objectListing{prefix: strings.TrimPrefix(directory, "/"), seen: make(map[string]bool)}
	request := &oss.ListObjectsV2Request{Bucket: s.bucket, Prefix: &listing.prefix, Delimiter: oss.Ptr("/")}
	for {
		page, err := s.client.ListObjectsV2(ctx, request)
		if err != nil {
			return nil, ossError(err)
		}
		for _, folder := range page.CommonPrefixes {
			listing.add(oss.ToString(folder.Prefix), domain.FileEntry{Mode: os.ModeDir})
		}
		for _, item := range page.Contents {
			listing.add(oss.ToString(item.Key), domain.FileEntry{Size: item.Size, Modified: oss.ToTime(item.LastModified)})
		}
		if len(listing.entries) > 100_000 {
			return nil, errors.New("This OSS prefix contains too many entries to browse.")
		}
		next := oss.ToString(page.NextContinuationToken)
		if !page.IsTruncated || next == "" || next == oss.ToString(request.ContinuationToken) {
			return listing.entries, nil
		}
		request.ContinuationToken = page.NextContinuationToken
	}
}

func (s *ossStorage) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	entry := domain.FileEntry{Name: path.Base(name), Path: name}
	if strings.HasSuffix(name, "/") {
		entry.Mode = os.ModeDir
		return fileInfo{entry}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	info, err := s.client.HeadObject(ctx, &oss.HeadObjectRequest{Bucket: s.bucket, Key: oss.Ptr(strings.TrimPrefix(name, "/"))})
	if err != nil {
		return nil, ossError(err)
	}
	entry.Size, entry.Modified = info.ContentLength, oss.ToTime(info.LastModified)
	return fileInfo{entry}, nil
}

func (s *ossStorage) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	result, err := s.client.GetObject(ctx, &oss.GetObjectRequest{Bucket: s.bucket, Key: oss.Ptr(strings.TrimPrefix(name, "/"))})
	if err != nil {
		return nil, ossError(err)
	}
	return result.Body, nil
}

func (s *ossStorage) Upload(ctx context.Context, name string, body io.ReadSeeker, size int64) error {
	if size > 5_000_000_000 {
		return errors.New("This OSS upload exceeds the 5 GB single-request limit.")
	}
	// The OSS S3-compatible API does not document GetBucketVersioning.
	// Use the native API to verify that the upload's guard will apply.
	checkCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	status, err := s.client.GetBucketVersioning(checkCtx, &oss.GetBucketVersioningRequest{Bucket: s.bucket})
	cancel()
	if err != nil {
		return fmt.Errorf("Could not verify the bucket's versioning status: %w", ossError(err))
	}
	if oss.ToString(status.VersionStatus) != "" {
		return errors.New("This provider cannot prevent overwrites on a bucket with versioning enabled or suspended.")
	}
	_, err = s.client.PutObject(ctx, &oss.PutObjectRequest{
		Bucket: s.bucket, Key: oss.Ptr(strings.TrimPrefix(name, "/")), Body: body,
		ContentLength: &size, ForbidOverwrite: oss.Ptr("true"),
	})
	return ossError(err)
}
