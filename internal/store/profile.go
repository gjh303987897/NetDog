package store

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"netdog/internal/brand"
)

// MigrateDesktopProfile takes a private copy of the previous native profile
// on first launch. Publish the whole copy together so a failed migration can
// be retried and the original profile remains available.
func MigrateDesktopProfile(appData string) error {
	destination := filepath.Join(appData, brand.Name)
	if _, err := os.Lstat(destination); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range []string{"Netcatty", "netcatty", "netcatty-native"} {
		source := filepath.Join(appData, name)
		// The native vault is distinct from the upstream Electron profile.
		if info, err := os.Lstat(filepath.Join(source, "native", fileName)); err == nil && info.Mode().IsRegular() {
			return migrateProfile(source, destination)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func migrateProfile(source, destination string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".netdog-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range []string{"native", "plugins", "known_hosts"} {
		err := fs.WalkDir(root.FS(), name, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				if path == name && errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			target := filepath.Join(stage, filepath.FromSlash(path))
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") && entry.Name() != ".state" {
					return fs.SkipDir
				}
				return os.MkdirAll(target, 0o700)
			}
			if !entry.Type().IsRegular() || strings.HasSuffix(entry.Name(), ".tmp") || strings.HasPrefix(entry.Name(), ".write-") {
				return nil
			}
			return copyProfileFile(root, filepath.FromSlash(path), target)
		})
		if err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(stage, "native", fileName)); err != nil {
		return fmt.Errorf("migrate native vault: %w", err)
	}
	if err := os.Rename(stage, destination); err != nil {
		// Another launch might have completed the same profile migration.
		if _, statErr := os.Stat(filepath.Join(destination, "native", fileName)); statErr == nil {
			return nil
		}
		return fmt.Errorf("publish NetDog profile: %w", err)
	}
	return nil
}

func copyProfileFile(root *os.Root, source, destination string) error {
	input, err := root.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	return errors.Join(copyErr, output.Close())
}
