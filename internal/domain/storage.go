package domain

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

type StorageProtocol string

const (
	StorageWebDAV StorageProtocol = "webdav"
	StorageSMB    StorageProtocol = "smb"
	StorageS3     StorageProtocol = "s3"
)

// StorageConnection is a device-local connection to a WebDAV root, SMB share, or S3 bucket.
type StorageConnection struct {
	ID           string          `json:"id"`
	Protocol     StorageProtocol `json:"protocol"`
	Label        string          `json:"label"`
	Endpoint     string          `json:"endpoint,omitempty"`
	Username     string          `json:"username,omitempty"`
	Password     string          `json:"password,omitempty"`
	Bucket       string          `json:"bucket,omitempty"`
	Region       string          `json:"region,omitempty"`
	AccessKey    string          `json:"accessKey,omitempty"`
	SecretKey    string          `json:"secretKey,omitempty"`
	SessionToken string          `json:"sessionToken,omitempty"`
	SMBHost      string          `json:"smbHost,omitempty"`
	SMBPort      string          `json:"smbPort,omitempty"`
	SMBShare     string          `json:"smbShare,omitempty"`
	SMBDomain    string          `json:"smbDomain,omitempty"`
	S3Provider   S3Provider      `json:"s3Provider,omitempty"`
	R2AccountID  string          `json:"r2AccountId,omitempty"`
	PathStyle    bool            `json:"pathStyle,omitempty"`
}

func (connection StorageConnection) Normalize() (StorageConnection, error) {
	connection.Label = strings.TrimSpace(connection.Label)
	connection.Endpoint = strings.TrimSpace(connection.Endpoint)
	connection.Username = strings.TrimSpace(connection.Username)
	connection.Bucket = strings.TrimSpace(connection.Bucket)
	connection.Region = strings.TrimSpace(connection.Region)
	connection.AccessKey = strings.TrimSpace(connection.AccessKey)
	if connection.Protocol == StorageSMB {
		return connection.normalizeSMB()
	}
	connection.SMBHost, connection.SMBPort, connection.SMBShare, connection.SMBDomain = "", "", "", ""
	if connection.Protocol == StorageS3 {
		connection.R2AccountID = strings.TrimSpace(connection.R2AccountID)
		if _, err := connection.ResolveS3Endpoint(); err != nil {
			return StorageConnection{}, err
		}
	} else {
		connection.S3Provider, connection.R2AccountID = "", ""
	}
	if connection.Endpoint != "" {
		endpoint, err := url.Parse(connection.Endpoint)
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil ||
			endpoint.RawQuery != "" || endpoint.ForceQuery || strings.Contains(connection.Endpoint, "#") || endpoint.Opaque != "" {
			return StorageConnection{}, errors.New("Enter an HTTPS endpoint without embedded credentials, query, or fragment.")
		}
	}
	switch connection.Protocol {
	case StorageWebDAV:
		if connection.Endpoint == "" {
			return StorageConnection{}, errors.New("Enter the WebDAV server URL.")
		}
		if connection.Username == "" && connection.Password != "" {
			return StorageConnection{}, errors.New("Enter a username for the WebDAV password.")
		}
		connection.Bucket, connection.Region, connection.AccessKey, connection.SecretKey, connection.SessionToken, connection.PathStyle = "", "", "", "", "", false
		if connection.Label == "" {
			connection.Label = connection.Endpoint
		}
	case StorageS3:
		if connection.Bucket == "" || strings.ContainsAny(connection.Bucket, "/\\:?#% ") ||
			connection.Bucket == "." || connection.Bucket == ".." {
			return StorageConnection{}, errors.New("Enter a valid S3 bucket name.")
		}
		if connection.AccessKey == "" || connection.SecretKey == "" {
			return StorageConnection{}, errors.New("Enter the S3 access key and secret key.")
		}
		if connection.Region == "" {
			connection.Region = "us-east-1"
		}
		if !validRegion(connection.Region) {
			return StorageConnection{}, errors.New("Enter a valid S3 region.")
		}
		connection.Username, connection.Password = "", ""
		if connection.Label == "" {
			connection.Label = connection.Bucket
		}
	default:
		return StorageConnection{}, errors.New("Select a storage protocol.")
	}
	return connection, nil
}

func (connection StorageConnection) normalizeSMB() (StorageConnection, error) {
	connection.SMBHost = strings.TrimSpace(connection.SMBHost)
	if host, ok := strings.CutPrefix(connection.SMBHost, "["); ok && strings.HasSuffix(host, "]") {
		connection.SMBHost = strings.TrimSuffix(host, "]")
	}
	if net.ParseIP(connection.SMBHost) == nil &&
		(connection.SMBHost == "" || strings.IndexFunc(connection.SMBHost, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r))
		}) >= 0) {
		return StorageConnection{}, errors.New("Enter an SMB hostname or IP address without a port or path.")
	}
	connection.SMBPort = strings.TrimSpace(connection.SMBPort)
	if connection.SMBPort == "" {
		connection.SMBPort = "445"
	}
	port, err := strconv.ParseUint(connection.SMBPort, 10, 16)
	if err != nil || port == 0 {
		return StorageConnection{}, errors.New("Enter an SMB port from 1 to 65535.")
	}
	connection.SMBShare = strings.TrimSpace(connection.SMBShare)
	if !ValidSMBPathComponent(connection.SMBShare) {
		return StorageConnection{}, errors.New("Enter one SMB share name without a path.")
	}
	connection.SMBDomain = strings.TrimSpace(connection.SMBDomain)
	if connection.Username == "" || strings.ContainsRune(connection.Username, '\\') {
		return StorageConnection{}, errors.New("Enter an SMB username. Put the domain in its own field.")
	}
	if connection.Label == "" {
		connection.Label = connection.SMBShare
	}
	connection.Endpoint, connection.Bucket, connection.Region, connection.AccessKey, connection.SecretKey, connection.SessionToken = "", "", "", "", "", ""
	connection.S3Provider, connection.R2AccountID, connection.PathStyle = "", "", false
	return connection, nil
}

// ValidSMBPathComponent accepts one share or file name, including administrative
// shares ending in $, while rejecting alternate data streams and separators.
func ValidSMBPathComponent(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:*?\"<>|\x00\r\n")
}
