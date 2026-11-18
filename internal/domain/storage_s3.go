package domain

import (
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
)

type S3Provider string

const (
	S3Generic S3Provider = ""
	S3MinIO   S3Provider = "minio"
	S3R2      S3Provider = "cloudflare-r2"
	S3OSS     S3Provider = "alibaba-oss"
	S3COS     S3Provider = "tencent-cos"
)

type S3Target struct {
	Endpoint    string
	Region      string
	PathStyle   bool
	BucketBound bool // The endpoint is a custom domain for this bucket.
}

// ResolveS3Endpoint derives provider defaults without writing them into the
// editable profile, so changing a region updates the generated endpoint.
func (connection StorageConnection) ResolveS3Endpoint() (S3Target, error) {
	target := S3Target{Endpoint: connection.Endpoint, Region: connection.Region, PathStyle: connection.PathStyle}
	if target.Region == "" {
		target.Region = "us-east-1"
	}
	switch connection.S3Provider {
	case S3Generic:
	case S3MinIO:
		if target.Endpoint == "" {
			return S3Target{}, errors.New("Enter the HTTPS endpoint for MinIO.")
		}
	case S3R2:
		if target.Endpoint == "" {
			if _, err := hex.DecodeString(connection.R2AccountID); len(connection.R2AccountID) != 32 || err != nil {
				return S3Target{}, errors.New("Enter the Cloudflare account ID or an R2 endpoint.")
			}
			target.Endpoint = "https://" + strings.ToLower(connection.R2AccountID) + ".r2.cloudflarestorage.com"
		}
		target.Region, target.PathStyle = "auto", true
	case S3OSS, S3COS:
		if !validRegion(connection.Region) {
			return S3Target{}, errors.New("Enter the bucket's provider region.")
		}
		if connection.S3Provider == S3OSS {
			if target.Endpoint == "" {
				target.Endpoint = "https://oss-" + target.Region + ".aliyuncs.com"
			} else if endpoint, err := url.Parse(target.Endpoint); err == nil {
				// Regional OSS endpoints still need the bucket in the host.
				host := strings.ToLower(strings.TrimSuffix(endpoint.Hostname(), "."))
				target.BucketBound = !strings.HasSuffix(host, ".aliyuncs.com") || strings.HasPrefix(host, connection.Bucket+".")
			}
		} else if target.Endpoint == "" {
			target.Endpoint = "https://cos." + target.Region + ".myqcloud.com"
		}
		target.PathStyle = false
	default:
		return S3Target{}, errors.New("Select a recognized S3 provider.")
	}
	return target, nil
}

func validRegion(region string) bool {
	if region == "" || strings.HasPrefix(region, "-") || strings.HasSuffix(region, "-") {
		return false
	}
	for _, r := range region {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
