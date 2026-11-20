package store

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"netcatty/internal/domain"
)

const (
	sshConfigSize  = 1 << 20
	sshConfigLines = 8192
	sshConfigFiles = 128
	sshConfigDepth = 16
	sshConfigHosts = 512
)

type sshDirective struct {
	name         string
	args         []string
	includes     [][]sshDirective
	issue        string
	proxyCommand bool
}

type sshConfigReader struct {
	root       *os.Root
	base, home string
	files      int
	lines      int
	size       int64
}

type SSHConfigSyntaxError struct {
	File string
	Line int
}

func (e *SSHConfigSyntaxError) Error() string {
	return fmt.Sprintf("Invalid SSH config syntax in %s at line %d.", e.File, e.Line)
}

// ReadSSHConfig builds a preview from a user-selected OpenSSH client config.
// Desktop imports can follow Include within the source directory. Mobile
// document pickers provide an isolated copy of the selected file.
func ReadSSHConfig(source, home, username string, allowIncludes bool) ([]domain.SSHConfigEntry, error) {
	abs, err := filepath.Abs(source)
	if err != nil {
		return nil, errors.New("Could not read the SSH config file.")
	}
	r := sshConfigReader{base: filepath.Dir(abs), home: home}
	if allowIncludes {
		r.root, err = os.OpenRoot(r.base)
		if err != nil {
			return nil, errors.New("Could not open the SSH config directory.")
		}
		defer r.root.Close()
	}
	fsys := os.DirFS(r.base)
	if r.root != nil {
		fsys = r.root.FS()
	}
	lines, err := r.read(fsys, filepath.Base(abs), 0)
	if err != nil {
		return nil, err
	}
	return previewSSHConfig(lines, username)
}

func (r *sshConfigReader) read(fsys fs.FS, name string, depth int) ([]sshDirective, error) {
	if depth >= sshConfigDepth || r.files >= sshConfigFiles || r.size >= sshConfigSize {
		return nil, errors.New("The SSH config exceeds the import limits.")
	}
	r.files++
	info, err := fs.Stat(fsys, name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("Could not read the SSH config file.")
	}
	file, err := fsys.Open(name)
	if err != nil {
		return nil, errors.New("Could not read the SSH config file.")
	}
	data, err := io.ReadAll(io.LimitReader(file, sshConfigSize-r.size+1))
	_ = file.Close()
	if err != nil {
		return nil, errors.New("Could not read the SSH config file.")
	}
	r.size += int64(len(data))
	if r.size > sshConfigSize {
		return nil, errors.New("The SSH config exceeds the import limits.")
	}

	var lines []sshDirective
	scan := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	for line := 1; scan.Scan(); line++ {
		key, args, ok := sshConfigTokens(scan.Text())
		if !ok {
			return nil, &SSHConfigSyntaxError{File: filepath.Base(name), Line: line}
		}
		if key == "" {
			continue
		}
		r.lines++
		if r.lines > sshConfigLines {
			return nil, errors.New("The SSH config exceeds the import limits.")
		}
		d := sshDirective{name: key, args: args}
		switch key {
		case "include":
			r.include(&d, depth+1)
		case "proxycommand":
			// OpenSSH compares the raw command to "none", so a quoted
			// command or a command with a trailing comment is still a proxy.
			raw := strings.TrimSpace(scan.Text())
			d.proxyCommand = !strings.EqualFold(strings.TrimLeft(raw[len(key):], " \t="), "none")
		}
		lines = append(lines, d)
	}
	if scan.Err() != nil {
		return nil, errors.New("The SSH config exceeds the import limits.")
	}
	return lines, nil
}

func (r *sshConfigReader) include(d *sshDirective, depth int) {
	if r.root == nil {
		d.issue = "This file references other SSH config files. Import a self-contained config on this device."
		return
	}
	for _, arg := range d.args {
		if strings.ContainsAny(arg, "$%") {
			d.issue = "An Include path uses unsupported expansion."
			return
		}
		if strings.HasPrefix(arg, "~/") && r.home != "" {
			arg = filepath.Join(r.home, arg[2:])
		} else if strings.HasPrefix(arg, "~") {
			d.issue = "An Include path uses unsupported expansion."
			return
		}
		if filepath.IsAbs(arg) {
			rel, err := filepath.Rel(r.base, arg)
			if err != nil {
				d.issue = "An Include path is outside the SSH config directory."
				return
			}
			arg = rel
		}
		arg = filepath.ToSlash(filepath.Clean(arg))
		if arg == "." || !fs.ValidPath(arg) || strings.Contains(arg, "\\") {
			d.issue = "An Include path is outside the SSH config directory."
			return
		}
		fsys := r.root.FS()
		matches, err := fs.Glob(fsys, arg)
		if err != nil {
			d.issue = "An included SSH config could not be read."
			return
		}
		// fs.Glob may hide a permission or root escape error.
		if len(matches) == 0 {
			prefix := arg
			for strings.ContainsAny(prefix, "*?[") {
				prefix = filepath.ToSlash(filepath.Dir(prefix))
			}
			if _, err := fs.Stat(fsys, prefix); err != nil && !errors.Is(err, fs.ErrNotExist) {
				d.issue = "An included SSH config could not be read."
				return
			}
		}
		patternParts := strings.Split(arg, "/")
		for _, name := range matches {
			hidden := false
			for i, part := range strings.Split(name, "/") {
				if strings.HasPrefix(part, ".") && !strings.HasPrefix(patternParts[i], ".") {
					hidden = true
					break
				}
			}
			if hidden {
				continue
			}
			lines, err := r.read(fsys, name, depth)
			if err != nil {
				d.issue = "An included SSH config could not be read."
				return
			}
			d.includes = append(d.includes, lines)
		}
	}
}

// sshConfigTokens handles whitespace, an optional key/value equals sign,
// quoted values and comments. It does not evaluate shell syntax.
func sshConfigTokens(line string) (string, []string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil, true
	}
	i := strings.IndexAny(line, " \t=#")
	if i < 0 || strings.IndexByte(line[:i], 0) != -1 {
		return "", nil, false
	}
	key := strings.ToLower(line[:i])
	line = strings.TrimSpace(line[i:])
	if strings.HasPrefix(line, "=") {
		line = strings.TrimSpace(line[1:])
	}
	var args []string
	for line != "" && line[0] != '#' {
		var value strings.Builder
		var quote byte
		n := 0
		for ; n < len(line); n++ {
			ch := line[n]
			switch {
			case quote == 0 && (ch == ' ' || ch == '\t' || ch == '#'):
				goto end
			case quote == 0 && (ch == '"' || ch == '\''):
				quote = ch
			case quote != 0 && ch == quote:
				quote = 0
			case ch == '\\' && n+1 < len(line) && strings.ContainsRune(" \t\"'\\#", rune(line[n+1])):
				n++
				value.WriteByte(line[n])
			default:
				value.WriteByte(ch)
			}
		}
	end:
		if quote != 0 || strings.IndexByte(value.String(), 0) != -1 {
			return "", nil, false
		}
		args = append(args, value.String())
		line = strings.TrimSpace(line[n:])
	}
	return key, args, key != "" && len(args) > 0
}

func previewSSHConfig(lines []sshDirective, username string) ([]domain.SSHConfigEntry, error) {
	var aliases []string
	seen := make(map[string]bool)
	var discover func([]sshDirective)
	discover = func(lines []sshDirective) {
		for _, d := range lines {
			if d.name == "host" {
				for _, name := range d.args {
					if !strings.ContainsAny(name, "*?!") && validSSHConfigHost(name) && !seen[name] {
						aliases = append(aliases, name)
						seen[name] = true
					}
				}
			}
			for _, included := range d.includes {
				discover(included)
			}
		}
	}
	discover(lines)
	if len(aliases) == 0 {
		// A config may contain only Include statements. Surface inaccessible
		// global includes rather than reporting the file as simply empty.
		resolver := sshConfigResolver{lines: lines}
		if issue := resolver.evaluate("netcatty-config-preview.invalid").issue; issue != "" {
			return nil, errors.New(issue)
		}
	}
	if len(aliases) > sshConfigHosts {
		return nil, errors.New("The SSH config exceeds the import limits.")
	}
	result := make([]domain.SSHConfigEntry, 0, len(aliases))
	resolver := sshConfigResolver{lines: lines}
	for _, alias := range aliases {
		target := resolver.evaluate(alias)
		if !target.declared {
			continue
		}
		entry := domain.SSHConfigEntry{Alias: alias}
		entry.Route, entry.Issue = resolver.route(sshJumpSpec{alias: alias}, false, username, nil)
		result = append(result, entry)
	}
	return result, nil
}
