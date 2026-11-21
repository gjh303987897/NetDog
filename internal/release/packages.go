package release

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
)

func (b *builder) packageTarget(ctx context.Context, t target, src string) error {
	name := fmt.Sprintf("%s-%s-%s", b.cfg.Slug, b.cfg.Version, t.dir())
	if t.OS == "linux" {
		icon, err := linuxIcon(src)
		if err != nil {
			return err
		}
		for _, format := range b.formats {
			if format == "appimage" {
				err = b.appImage(ctx, t, src, filepath.Join(b.stage, name+".AppImage"), icon)
			} else {
				err = b.flatpak(ctx, t, src, filepath.Join(b.stage, name+".flatpak"), icon)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	payload := filepath.Join(b.work, "payload-"+t.dir())
	if err := os.MkdirAll(payload, 0o755); err != nil {
		return err
	}
	required := []string{"Netcatty.app"}
	ext, format := ".tar.gz", "tar.gz"
	if t.OS == "windows" {
		required = []string{"Netcatty.exe", "ghostty-vt.dll"}
		ext, format = ".zip", "zip"
	} else {
		for _, file := range []string{"Contents/MacOS/Netcatty", "Contents/Resources/libghostty-vt.dylib", "Contents/Info.plist"} {
			if _, err := os.Stat(filepath.Join(src, "Netcatty.app", filepath.FromSlash(file))); err != nil {
				return fmt.Errorf("missing macOS bundle resource: %w", err)
			}
		}
	}
	for _, file := range required {
		if err := copyTree(filepath.Join(src, file), filepath.Join(payload, file)); err != nil {
			return err
		}
	}
	if err := copyTree(filepath.Join(b.source, "LICENSE"), filepath.Join(payload, "LICENSE")); err != nil {
		return err
	}
	file := filepath.Join(b.stage, name+ext)
	if err := archive(ctx, payload, file, t.OS == "windows"); err != nil {
		return err
	}
	return b.record(t, format, file)
}

func desktopEntry(icon, command string) string {
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Netcatty
Comment=SSH manager and terminal workspace
Exec=%s %%u
Icon=%s
Terminal=false
Categories=Network;RemoteAccess;
MimeType=x-scheme-handler/netcatty;
StartupWMClass=app.netcatty.desktop
`, command, icon)
}

func (b *builder) linuxPayload(src, dst string) error {
	for _, file := range []string{"netcatty", "libghostty-vt.so"} {
		if err := copyFile(filepath.Join(src, file), filepath.Join(dst, file), 0o755); err != nil {
			return err
		}
	}
	return copyFile(filepath.Join(b.source, "LICENSE"), filepath.Join(dst, "LICENSE"), 0o644)
}

func linuxIcon(src string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(src, "netcatty.png"))
	if err != nil {
		return "", err
	}
	icon, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	scaled := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), icon, icon.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, scaled); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (b *builder) appImage(ctx context.Context, t target, src, output, iconPNG string) error {
	dir := filepath.Join(b.work, "appimage-"+t.Arch, "Netcatty.AppDir")
	if err := b.linuxPayload(src, filepath.Join(dir, "usr", "lib", "netcatty")); err != nil {
		return err
	}
	// MyGo loads GTK with dlopen: its binary does not link GTK. Keep the
	// project's documented host GTK dependency explicit; the terminal library
	// is always bundled and never downloaded when the packaged app runs.
	launcher := `#!/bin/sh
set -eu
appdir="${APPDIR:-$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)}"
export LD_LIBRARY_PATH="$appdir/usr/lib/netcatty${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec "$appdir/usr/lib/netcatty/netcatty" "$@"
`
	if err := writeFile(filepath.Join(dir, "AppRun"), launcher, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "netcatty.desktop"), desktopEntry("netcatty", "netcatty"), 0o644); err != nil {
		return err
	}
	for _, icon := range []string{"netcatty.png", ".DirIcon", "usr/share/icons/hicolor/512x512/apps/netcatty.png"} {
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(icon)), iconPNG, 0o644); err != nil {
			return err
		}
	}
	// A host appimagetool can package either architecture without executing the
	// target binary. --runtime-file also supports fully offline packaging.
	args := []string{"--no-appstream", "--comp", "zstd", "--mksquashfs-opt", "-processors", "--mksquashfs-opt", strconv.Itoa(b.limits.Jobs)}
	if b.opts.AppImageRuntimeDir != "" {
		args = append(args, "--runtime-file", filepath.Join(b.opts.AppImageRuntimeDir, "runtime-"+t.linuxArch()))
	}
	args = append(args, dir, output)
	if err := b.run(ctx, b.source, []string{"ARCH=" + t.linuxArch(), "VERSION=" + b.cfg.Version, "APPIMAGE_EXTRACT_AND_RUN=1"}, b.opts.AppImageTool, args...); err != nil {
		return err
	}
	if err := os.Chmod(output, 0o755); err != nil {
		return err
	}
	return b.record(t, "appimage", output)
}

func (b *builder) flatpak(ctx context.Context, t target, src, output, iconPNG string) error {
	dir := filepath.Join(b.work, "flatpak-"+t.Arch)
	files := filepath.Join(dir, "files")
	if err := b.linuxPayload(src, filepath.Join(files, "lib", "netcatty")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "var"), 0o755); err != nil {
		return err
	}
	launcher := `#!/bin/sh
set -eu
export LD_LIBRARY_PATH="/app/lib/netcatty${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec /app/lib/netcatty/netcatty "$@"
`
	if err := writeFile(filepath.Join(files, "bin", "netcatty"), launcher, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(files, "share", "applications", b.cfg.Identifier+".desktop"), desktopEntry(b.cfg.Identifier, "netcatty"), 0o644); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(files, "share", "icons", "hicolor", "512x512", "apps", b.cfg.Identifier+".png"), iconPNG, 0o644); err != nil {
		return err
	}
	metadata := fmt.Sprintf("[Application]\nname=%s\nruntime=org.freedesktop.Platform/%s/%s\nsdk=org.freedesktop.Sdk/%s/%s\n",
		b.cfg.Identifier, t.linuxArch(), b.opts.RuntimeVersion, t.linuxArch(), b.opts.RuntimeVersion)
	if err := writeFile(filepath.Join(dir, "metadata"), metadata, 0o644); err != nil {
		return err
	}
	metainfo := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<component type="desktop-application">
  <id>app.netcatty.desktop</id>
  <name>Netcatty</name>
  <summary>SSH manager and terminal workspace</summary>
  <metadata_license>CC0-1.0</metadata_license>
  <project_license>GPL-3.0-or-later</project_license>
  <description><p>A native SSH manager with local terminals, SFTP and sandboxed WASM plugins.</p></description>
  <launchable type="desktop-id">app.netcatty.desktop.desktop</launchable>
  <url type="homepage">https://github.com/binaricat/Netcatty</url>
  <releases><release version="%s"/></releases>
</component>
`, b.cfg.Version)
	if err := writeFile(filepath.Join(files, "share", "metainfo", b.cfg.Identifier+".metainfo.xml"), metainfo, 0o644); err != nil {
		return err
	}
	// Everything is precompiled. Finalizing and exporting metadata never runs
	// ARM executables and needs neither a target SDK installation nor QEMU.
	args := append([]string{"build-finish"}, flatpakPermissions()...)
	args = append(args, dir)
	if err := b.run(ctx, b.source, nil, b.opts.Flatpak, args...); err != nil {
		return err
	}
	repo := filepath.Join(b.work, "flatpak-repo-"+t.Arch)
	if err := b.run(ctx, b.source, nil, b.opts.Flatpak, "build-export", "--arch="+t.linuxArch(), "--disable-sandbox", repo, dir, "stable"); err != nil {
		return err
	}
	if err := b.run(ctx, b.source, nil, b.opts.Flatpak, "build-bundle", "--arch="+t.linuxArch(),
		"--runtime-repo=https://flathub.org/repo/flathub.flatpakrepo", repo, output, b.cfg.Identifier, "stable"); err != nil {
		return err
	}
	return b.record(t, "flatpak", output)
}

func flatpakPermissions() []string {
	return strings.Fields(`--command=netcatty --share=network --share=ipc
--socket=wayland --socket=fallback-x11 --socket=ssh-auth --device=dri
--filesystem=home --talk-name=org.kde.StatusNotifierWatcher`)
}
