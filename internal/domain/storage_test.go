package domain

import "testing"

func TestStorageConnectionNormalize(t *testing.T) {
	for _, endpoint := range []string{"http://example.org", "https://user:secret@example.org", "https://example.org?token=secret", "https://example.org/#secret"} {
		if _, err := (StorageConnection{Protocol: StorageWebDAV, Endpoint: endpoint}).Normalize(); err == nil {
			t.Fatalf("accepted invalid endpoint: %q", endpoint)
		}
	}
	connection, err := (StorageConnection{Protocol: StorageS3, Bucket: " bucket ", AccessKey: "key", SecretKey: " secret ", Password: "unrelated"}).Normalize()
	if err != nil || connection.Region != "us-east-1" || connection.Label != "bucket" || connection.SecretKey != " secret " || connection.Password != "" {
		t.Fatal("normalization changed the secret, retained unrelated credentials, or omitted defaults")
	}
}

func TestStorageSMBProfile(t *testing.T) {
	profile := StorageConnection{Protocol: StorageSMB, SMBHost: "[::1]", SMBShare: "Media $", Username: "reader", Password: " secret ", AccessKey: "stale"}
	got, err := profile.Normalize()
	if err != nil || got.SMBHost != "::1" || got.SMBPort != "445" || got.Label != "Media $" || got.Password != " secret " || got.AccessKey != "" {
		t.Fatal("valid SMB settings did not normalize", err)
	}
	for _, name := range []string{"", ".", "..", "files/sub", `files\sub`, "files:stream"} {
		profile.SMBShare = name
		if _, err := profile.Normalize(); err == nil {
			t.Errorf("accepted invalid SMB share %q", name)
		}
	}
}

func TestS3PresetTargets(t *testing.T) {
	const account = "00112233445566778899AABBCCDDEEFF"
	for _, test := range []struct {
		name, region, endpoint, accountID string
		provider                          S3Provider
		want                              S3Target
	}{
		{name: "old AWS profile", want: S3Target{Region: "us-east-1"}},
		{name: "MinIO", provider: S3MinIO, endpoint: "https://minio.example", want: S3Target{Endpoint: "https://minio.example", Region: "us-east-1"}},
		{name: "R2", provider: S3R2, accountID: account, want: S3Target{Endpoint: "https://00112233445566778899aabbccddeeff.r2.cloudflarestorage.com", Region: "auto", PathStyle: true}},
		{name: "OSS regional", provider: S3OSS, region: "cn-hangzhou", want: S3Target{Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Region: "cn-hangzhou"}},
		{name: "OSS Virginia", provider: S3OSS, region: "us-east-1", want: S3Target{Endpoint: "https://oss-us-east-1.aliyuncs.com", Region: "us-east-1"}},
		{name: "OSS custom", provider: S3OSS, region: "cn-hangzhou", endpoint: "https://bucket.example", want: S3Target{Endpoint: "https://bucket.example", Region: "cn-hangzhou", BucketBound: true}},
		{name: "COS", provider: S3COS, region: "ap-guangzhou", want: S3Target{Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Region: "ap-guangzhou"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			profile := StorageConnection{Protocol: StorageS3, S3Provider: test.provider, Endpoint: test.endpoint,
				Region: test.region, R2AccountID: test.accountID, Bucket: "bucket-1250000000", AccessKey: "key", SecretKey: "secret"}
			profile, err := profile.Normalize()
			if err != nil {
				t.Fatal(err)
			}
			got, err := profile.ResolveS3Endpoint()
			if err != nil || got != test.want || profile.Endpoint != test.endpoint {
				t.Fatalf("resolved target = %+v, err = %v", got, err)
			}
		})
	}
}
