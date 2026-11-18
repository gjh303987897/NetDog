package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"netcatty/internal/domain"
)

type s3Storage struct {
	provider domain.S3Provider
	bucket   *string
	client   *s3.Client
	http     *http.Client
}

func newS3(connection domain.StorageConnection, target domain.S3Target, client *http.Client) *s3Storage {
	options := s3.Options{
		Region:       target.Region,
		UsePathStyle: target.PathStyle,
		HTTPClient:   client,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: connection.AccessKey, SecretAccessKey: connection.SecretKey,
				SessionToken: connection.SessionToken, Source: "Netcatty"}, nil
		}),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if target.Endpoint != "" {
		options.BaseEndpoint = aws.String(target.Endpoint)
	}
	return &s3Storage{provider: connection.S3Provider, bucket: aws.String(connection.Bucket), client: s3.New(options), http: client}
}

func (s *s3Storage) Close() { s.http.CloseIdleConnections() }

func s3Error(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "FileAlreadyExists", "ObjectAlreadyExists":
			return os.ErrExist
		}
	}
	var response *smithyhttp.ResponseError
	if errors.As(err, &response) {
		switch response.HTTPStatusCode() {
		case http.StatusNotFound:
			return os.ErrNotExist
		case http.StatusPreconditionFailed:
			return os.ErrExist
		}
		// Service-supplied error messages can include credentials or tokens.
		return fmt.Errorf("S3 returned HTTP %d (%s)", response.HTTPStatusCode(), http.StatusText(response.HTTPStatusCode()))
	}
	var operation *smithy.OperationError
	if errors.As(err, &operation) {
		return fmt.Errorf("S3 %s failed. Check the endpoint, region, and network connection.", operation.Operation())
	}
	return errors.New("The S3 request failed.")
}

func (s *s3Storage) List(ctx context.Context, directory string) ([]domain.FileEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	prefix := strings.TrimPrefix(directory, "/")
	paginator := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: s.bucket, Prefix: aws.String(prefix), Delimiter: aws.String("/"), EncodingType: types.EncodingTypeUrl,
	}, func(options *s3.ListObjectsV2PaginatorOptions) { options.StopOnDuplicateToken = true })
	listing := objectListing{prefix: prefix, seen: make(map[string]bool)}
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, s3Error(err)
		}
		// Some compatible services omit EncodingType and return literal keys.
		add := func(value *string, entry domain.FileEntry) {
			key := aws.ToString(value)
			if page.EncodingType == types.EncodingTypeUrl {
				key, err = url.PathUnescape(key)
				if err != nil {
					return
				}
			}
			listing.add(key, entry)
		}
		for _, folder := range page.CommonPrefixes {
			add(folder.Prefix, domain.FileEntry{Mode: os.ModeDir})
		}
		for _, item := range page.Contents {
			add(item.Key, domain.FileEntry{Size: aws.ToInt64(item.Size), Modified: aws.ToTime(item.LastModified)})
		}
		if len(listing.entries) > 100_000 {
			return nil, errors.New("This S3 prefix contains too many entries to browse.")
		}
	}
	return listing.entries, nil
}

func (s *s3Storage) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if strings.HasSuffix(name, "/") {
		return fileInfo{domain.FileEntry{Name: path.Base(name), Path: name, Mode: os.ModeDir}}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	result, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: s.bucket, Key: aws.String(strings.TrimPrefix(name, "/"))})
	if err != nil {
		return nil, s3Error(err)
	}
	return fileInfo{domain.FileEntry{Name: path.Base(name), Path: name, Size: aws.ToInt64(result.ContentLength), Modified: aws.ToTime(result.LastModified)}}, nil
}

func (s *s3Storage) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: s.bucket, Key: aws.String(strings.TrimPrefix(name, "/"))})
	if err != nil {
		return nil, s3Error(err)
	}
	return result.Body, nil
}

func (s *s3Storage) Upload(ctx context.Context, name string, body io.ReadSeeker, size int64) error {
	const maxSinglePut = 5_000_000_000
	if size > maxSinglePut {
		return errors.New("This S3 upload exceeds the 5 GB single-request limit.")
	}
	input := &s3.PutObjectInput{
		Bucket: s.bucket, Key: aws.String(strings.TrimPrefix(name, "/")), Body: body,
		ContentLength: aws.Int64(size), IfNoneMatch: aws.String("*"),
	}
	if s.provider != domain.S3COS {
		_, err := s.client.PutObject(ctx, input)
		return s3Error(err)
	}
	// COS ignores its no-overwrite header on versioned buckets. Require a
	// successful status check before sending an upload.
	checkCtx, cancel := context.WithTimeout(ctx, metadataTimeout)
	status, err := s.client.GetBucketVersioning(checkCtx, &s3.GetBucketVersioningInput{Bucket: s.bucket})
	cancel()
	if err != nil {
		return fmt.Errorf("Could not verify the bucket's versioning status: %w", s3Error(err))
	}
	if status.Status != "" {
		return errors.New("This provider cannot prevent overwrites on a bucket with versioning enabled or suspended.")
	}
	input.IfNoneMatch = nil
	_, err = s.client.PutObject(ctx, input, func(options *s3.Options) {
		options.APIOptions = append(options.APIOptions, smithyhttp.SetHeaderValue("x-cos-forbid-overwrite", "true"))
	})
	return s3Error(err)
}
