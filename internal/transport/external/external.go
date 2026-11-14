package external

import (
	"fmt"
	"os/exec"
	"strconv"

	"netcatty/internal/domain"
)

// Command is an external terminal program and its arguments.
type Command struct {
	Path string
	Args []string
}

// BuildMosh returns the mosh client command for a host.
func BuildMosh(host domain.Host) (Command, error) {
	path, err := exec.LookPath("mosh")
	if err != nil {
		return Command{}, fmt.Errorf("mosh client was not found; install mosh on this computer and add it to PATH")
	}
	userHost := host.Username + "@" + host.Hostname
	if host.Username == "" {
		userHost = host.Hostname
	}
	args := []string{}
	if host.Port > 0 && host.Port != 22 {
		args = append(args, "--ssh=ssh -p "+strconv.Itoa(host.Port))
	}
	args = append(args, "--", userHost)
	return Command{Path: path, Args: args}, nil
}

// BuildET returns the Eternal Terminal client command for a host.
func BuildET(host domain.Host) (Command, error) {
	path, err := exec.LookPath("et")
	if err != nil {
		return Command{}, fmt.Errorf("et client was not found; install Eternal Terminal on this computer and add et to PATH")
	}
	userHost := host.Username + "@" + host.Hostname
	if host.Username == "" {
		userHost = host.Hostname
	}
	args := []string{}
	if host.ETPort > 0 && host.ETPort != 2022 {
		args = append(args, "--port", strconv.Itoa(host.ETPort))
	}
	args = append(args, userHost)
	return Command{Path: path, Args: args}, nil
}
