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
	required := []string{"NetDog.app"}
	ext, format := ".tar.gz", "tar.gz"
	if t.OS == "windows" {
		required = []string{"NetDog.exe", "ghostty-vt.dll"}
		ext, format = ".zip", "zip"
	} else {
		for _, file := range []string{"Contents/MacOS/NetDog", "Contents/Resources/libghostty-vt.dylib", "Contents/Info.plist"} {
			if _, err := os.Stat(filepath.Join(src, "NetDog.app", filepath.FromSlash(file))); err != nil {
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
Name=NetDog
Comment=SSH manager and terminal workspace
Exec=%s %%u
Icon=%s
Terminal=false
Categories=Network;RemoteAccess;
MimeType=x-scheme-handler/netdog;
StartupWMClass=netdog
`, command, icon)
}

func (b *builder) linuxPayload(src, dst string) error {
	for _, file := range []string{"netdog", "libghostty-vt.so"} {
		if err := copyFile(filepath.Join(src, file), filepath.Join(dst, file), 0o755); err != nil {
			return err
		}
	}
	return copyFile(filepath.Join(b.source, "LICENSE"), filepath.Join(dst, "LICENSE"), 0o644)
}

func linuxIcon(src string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(src, "netdog.png"))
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
	dir := filepath.Join(b.work, "appimage-"+t.Arch, "NetDog.AppDir")
	if err := b.linuxPayload(src, filepath.Join(dir, "usr", "lib", "netdog")); err != nil {
		return err
	}
	// MyGo loads GTK with dlopen: its binary does not link GTK. Keep the
	// project's documented host GTK dependency explicit; the terminal library
	// is always bundled and never downloaded when the packaged app runs.
	launcher := `#!/bin/sh
set -eu
appdir="${APPDIR:-$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)}"
export LD_LIBRARY_PATH="$appdir/usr/lib/netdog${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec "$appdir/usr/lib/netdog/netdog" "$@"
`
	if err := writeFile(filepath.Join(dir, "AppRun"), launcher, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "netdog.desktop"), desktopEntry("netdog", "netdog"), 0o644); err != nil {
		return err
	}
	for _, icon := range []string{"netdog.png", ".DirIcon", "usr/share/icons/hicolor/512x512/apps/netdog.png"} {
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
	if err := b.linuxPayload(src, filepath.Join(files, "lib", "netdog")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "var"), 0o755); err != nil {
		return err
	}
	launcher := `#!/bin/sh
set -eu
export LD_LIBRARY_PATH="/app/lib/netdog${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
exec /app/lib/netdog/netdog "$@"
`
	if err := writeFile(filepath.Join(files, "bin", "netdog"), launcher, 0o755); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(files, "share", "applications", b.cfg.Identifier+".desktop"), desktopEntry(b.cfg.Identifier, "netdog"), 0o644); err != nil {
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
  <id>app.netdog.desktop</id>
  <name>NetDog</name>
  <summary>SSH manager and terminal workspace</summary>
  <metadata_license>CC0-1.0</metadata_license>
  <project_license>GPL-3.0-or-later</project_license>
  <description><p>A native SSH manager with local terminals, SFTP and formatted command output.</p></description>
  <launchable type="desktop-id">app.netdog.desktop.desktop</launchable>
  <url type="homepage">https://github.com/gjh303987897/NetDog</url>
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
	return strings.Fields(`--command=netdog --share=network --share=ipc
--socket=wayland --socket=fallback-x11 --socket=ssh-auth --device=dri
--filesystem=home --talk-name=org.kde.StatusNotifierWatcher --talk-name=org.freedesktop.secrets`)
}
