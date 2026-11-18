package store

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"netcatty/internal/domain"
)

func TestStorageConnectionsAreEncryptedAndDeviceLocal(t *testing.T) {
	t.Setenv("NETCATTY_SECRET", "test-device-credential-key")
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	connections := []domain.StorageConnection{
		{ID: "dav", Protocol: domain.StorageWebDAV, Password: "enc:literal-password"},
		{ID: "s3", Protocol: domain.StorageS3, S3Provider: domain.S3R2, R2AccountID: "00112233445566778899aabbccddeeff",
			SecretKey: "literal-s3-key", SessionToken: "literal-session-token"},
		{ID: "smb", Protocol: domain.StorageSMB, SMBHost: "nas.local", SMBShare: "team", SMBPort: "445",
			Username: "user", SMBDomain: "WORKGROUP", Password: "literal-smb-password"},
	}
	if err := s.SaveStorageConnections(connections); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.storageConnectionsPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{connections[0].Password, connections[1].SecretKey, connections[1].SessionToken, connections[2].Password} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("storage credential was written in plaintext")
		}
	}
	loaded, err := s.LoadStorageConnections()
	if err != nil || !reflect.DeepEqual(connections, loaded) {
		t.Fatal("storage connections failed to round-trip", err)
	}
	if _, found, err := s.Load(); found || err != nil {
		t.Fatal("storage unexpectedly wrote to the syncable vault", err)
	}
	if err := s.SaveStorageConnections(nil); err != nil {
		t.Fatal(err)
	}
	if loaded, err := s.LoadStorageConnections(); err != nil || len(loaded) != 0 {
		t.Fatal("removing connections failed", err)
	}
}
