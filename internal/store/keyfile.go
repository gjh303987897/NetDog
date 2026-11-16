package store

import (
	"fmt"
	"io"
	"os"

	"netcatty/internal/domain"
)

// ReadSSHKeyFile reads only the explicitly selected regular file. Keys such as
// id_ed25519 have no extension; validation is based on content, not the name.
func ReadSSHKeyFile(path string) (domain.SSHKeyFile, error) {
	// Reject directories and special files before opening (a FIFO can block).
	info, err := os.Stat(path)
	if err != nil {
		return domain.SSHKeyFile{}, fmt.Errorf("Could not read the selected key file.")
	}
	if !info.Mode().IsRegular() || info.Size() > domain.MaxSSHKeyFileSize {
		return domain.SSHKeyFile{}, fmt.Errorf("Choose a regular key file no larger than 1 MiB.")
	}
	f, err := os.Open(path)
	if err != nil {
		return domain.SSHKeyFile{}, fmt.Errorf("Could not read the selected key file.")
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > domain.MaxSSHKeyFileSize {
		return domain.SSHKeyFile{}, fmt.Errorf("Choose a regular key file no larger than 1 MiB.")
	}
	data, err := io.ReadAll(io.LimitReader(f, domain.MaxSSHKeyFileSize+1))
	if err != nil {
		return domain.SSHKeyFile{}, fmt.Errorf("Could not read the selected key file.")
	}
	if len(data) > domain.MaxSSHKeyFileSize {
		return domain.SSHKeyFile{}, fmt.Errorf("Choose a regular key file no larger than 1 MiB.")
	}
	return domain.InspectSSHKeyFile(data)
}
