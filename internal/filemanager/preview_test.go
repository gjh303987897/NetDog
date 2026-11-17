package filemanager

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"netcatty/internal/domain"
)

func previewImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := range 4 {
		for x := range 8 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(20 + x*25), G: uint8(30 + y*50), B: 180, A: 255})
		}
	}
	return img
}

func previewPNG(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, previewImage()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestRichPreviewImageFormatsAndBounds(t *testing.T) {
	encoders := map[string]func(io.Writer, image.Image) error{
		"PNG":  png.Encode,
		"jpg":  func(w io.Writer, img image.Image) error { return jpeg.Encode(w, img, nil) },
		"jpeg": func(w io.Writer, img image.Image) error { return jpeg.Encode(w, img, nil) },
		"gif":  func(w io.Writer, img image.Image) error { return gif.Encode(w, img, nil) },
		"bmp":  bmp.Encode,
		"tif":  func(w io.Writer, img image.Image) error { return tiff.Encode(w, img, nil) },
		"tiff": func(w io.Writer, img image.Image) error { return tiff.Encode(w, img, nil) },
		"webp": func(w io.Writer, _ image.Image) error {
			// An 8 × 4 solid-color lossless WebP generated for this test.
			data, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvB8AAAAdQvKKUu/+BiOh/AAA=")
			if err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		},
	}
	for ext, encode := range encoders {
		t.Run(ext, func(t *testing.T) {
			var out bytes.Buffer
			if err := encode(&out, previewImage()); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "picture."+ext)
			if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := Local().loadPreview(context.Background(), file, false, domain.FileSortName)
			if err != nil || p.Kind != PreviewImage || p.Image == nil ||
				p.Width != 8 || p.Height != 4 || p.Image.Bounds() != image.Rect(0, 0, 8, 4) {
				t.Fatalf("image preview: %+v, err=%v", p, err)
			}
		})
	}
	t.Run("thumbnail", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "wide.png")
		var out bytes.Buffer
		if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 2400, 1200))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := Local().loadPreview(context.Background(), file, false, domain.FileSortName)
		if err != nil || p.Width != 2400 || p.Height != 1200 || p.Image.Bounds() != image.Rect(0, 0, 1600, 800) {
			t.Fatalf("bounded thumbnail: %+v err=%v", p, err)
		}
	})
}

func TestRichPreviewRejectsOversizeCorruptImagesAndSpecialFiles(t *testing.T) {
	fs, dir := Local(), t.TempDir()
	oversize := filepath.Join(dir, "large.png")
	file, err := os.Create(oversize)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(ImagePreviewLimit + 1); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	// A valid PNG header declaring too many pixels must be rejected before any
	// pixel buffer is allocated, even if its compressed body is absent.
	header := bytes.Clone(previewPNG(t)[:33])
	binary.BigEndian.PutUint32(header[16:20], 6000)
	binary.BigEndian.PutUint32(header[20:24], 5000)
	binary.BigEndian.PutUint32(header[29:33], crc32.ChecksumIEEE(header[12:29]))
	bomb := filepath.Join(dir, "pixels.png")
	if err := os.WriteFile(bomb, header, 0o600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.jpg")
	writeFixture(t, broken, "not an image")
	for _, name := range []string{oversize, bomb, broken} {
		p, err := fs.loadPreview(context.Background(), name, false, domain.FileSortName)
		if err != nil || p.Kind != PreviewUnavailable || p.Image != nil || p.Message == "" {
			t.Fatalf("unsafe image preview: %+v err=%v", p, err)
		}
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.png")
		if err := os.Symlink(broken, link); err != nil {
			t.Fatal(err)
		}
		p, err := fs.loadPreview(context.Background(), link, false, domain.FileSortName)
		if err != nil || p.Message != "No preview for symbolic links or special files." {
			t.Fatalf("symlink was followed: %+v err=%v", p, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fs.loadPreview(ctx, broken, false, domain.FileSortName); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled preview: %v", err)
	}
}

func TestRichPreviewMarkdownTextAndDirectory(t *testing.T) {
	fs, dir := Local(), t.TempDir()
	for _, tc := range []struct {
		name, text string
		kind       PreviewKind
	}{
		{"guide.MD", "# 你好\n\n**Markdown**\n", PreviewMarkdown},
		{"guide.markdown", "- one\n- two", PreviewMarkdown},
		{"notes.txt", "plain text", PreviewText},
		{"empty.md", "", PreviewMarkdown},
		{"binary.md", "\x00binary", PreviewUnavailable},
	} {
		file := filepath.Join(dir, tc.name)
		writeFixture(t, file, tc.text)
		p, err := fs.loadPreview(context.Background(), file, false, domain.FileSortName)
		if err != nil || p.Kind != tc.kind || p.Path != file || p.Name != tc.name ||
			(tc.kind != PreviewUnavailable && p.Text != tc.text) {
			t.Fatalf("%s preview: %+v err=%v", tc.name, p, err)
		}
	}
	large := filepath.Join(dir, "large.md")
	writeFixture(t, large, strings.Repeat("a", PreviewLimit-1)+"中文")
	p, err := fs.loadPreview(context.Background(), large, false, domain.FileSortName)
	if err != nil || p.Kind != PreviewMarkdown || !p.Truncated || len(p.Text) != PreviewLimit-1 {
		t.Fatalf("truncated Markdown: %+v err=%v", p, err)
	}
	writeFixture(t, filepath.Join(dir, ".hidden"), "hidden")
	p, err = fs.loadPreview(context.Background(), dir, false, domain.FileSortName)
	if err != nil || p.Kind != PreviewDirectory || strings.Contains(p.Text, ".hidden") {
		t.Fatalf("directory preview: %+v err=%v", p, err)
	}
	p, err = fs.loadPreview(context.Background(), dir, true, domain.FileSortName)
	if err != nil || !strings.Contains(p.Text, ".hidden") {
		t.Fatal("directory preview does not follow hidden-file visibility")
	}
}

func TestRichPreviewJPEGOrientation(t *testing.T) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, previewImage(), nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	data := append(bytes.Clone(out.Bytes()[:2]), 0xff, 0xe1, 0, byte(len(exif)+2))
	data = append(data, exif...)
	data = append(data, out.Bytes()[2:]...)
	file := filepath.Join(t.TempDir(), "portrait.jpg")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Local().loadPreview(context.Background(), file, false, domain.FileSortName)
	if err != nil || p.Width != 4 || p.Height != 8 || p.Image.Bounds() != image.Rect(0, 0, 4, 8) {
		t.Fatalf("JPEG orientation: %+v err=%v", p, err)
	}
	for n := range len(data) {
		_ = jpegOrientation(data[:n]) // Truncated EXIF offsets must never panic.
	}
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for y := range 2 {
		for x := range 3 {
			src.SetRGBA(x, y, color.RGBA{R: uint8(1 + x + y*3), A: 255})
		}
	}
	for orientation, want := range []string{"123456", "321654", "654321", "456123", "142536", "415263", "635241", "362514"} {
		dst := orientPreview(src, orientation+1)
		var got strings.Builder
		for y := range dst.Bounds().Dy() {
			for x := range dst.Bounds().Dx() {
				got.WriteByte('0' + dst.RGBAAt(x, y).R)
			}
		}
		if got.String() != want {
			t.Fatalf("orientation %d: got %s, want %s", orientation+1, got.String(), want)
		}
	}
}

func TestRichPreviewSFTPThroughJump(t *testing.T) {
	fs, raw := remoteFixture(t)
	if err := raw.Write("/guide.md", []byte("# Final target\n\n**Remote Markdown**")); err != nil {
		t.Fatal(err)
	}
	if err := raw.Write("/picture.png", previewPNG(t)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		kind PreviewKind
	}{
		{"/guide.md", PreviewMarkdown}, {"/picture.png", PreviewImage},
	} {
		p, err := fs.loadPreview(context.Background(), tc.path, false, domain.FileSortName)
		if err != nil || p.Kind != tc.kind || p.Path != tc.path {
			t.Fatalf("jump target preview: %+v err=%v", p, err)
		}
		if p.Kind == PreviewImage && p.Image == nil || p.Kind == PreviewMarkdown && !strings.Contains(p.Text, "Final target") {
			t.Fatal("remote file preview lost its contents")
		}
	}
}

func TestRichPreviewSelectionMouseStaleResultsAndRefresh(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, "a.md"), "# First file")
	writeFixture(t, filepath.Join(dir, "b.md"), "# Second file")
	var updates atomic.Int64
	s := New(Options{
		Directory: dir, NativePreview: true, OnChange: func() { updates.Add(1) },
		Connect: func(context.Context) (*FS, error) { return Local(), nil },
	})
	t.Cleanup(func() { _ = s.Close(); <-s.Done() })
	awaitState(t, s, func(state State) bool {
		return state.PreviewContent != nil && state.PreviewContent.Kind == PreviewMarkdown
	})
	_ = s.Resize(50, 24)
	// Pressing and releasing row five selects the second file, without
	// creating a multi-selection or opening an external application.
	send(t, s, "\x1b[<0;4;")
	send(t, s, "5M\x1b[<0;4;5m")
	awaitState(t, s, func(state State) bool {
		return state.Cursor == 1 && state.PreviewContent != nil && state.PreviewContent.Text == "# Second file"
	})
	original := s.CurrentPreview()
	s.previews <- previewResult{content: &Preview{Kind: PreviewMarkdown, Text: "obsolete"}, sequence: 0}
	send(t, s, "y")
	awaitState(t, s, func(state State) bool { return state.Clipboard == 1 })
	if s.CurrentPreview() != original || len(s.Snapshot().Selected) != 0 {
		t.Fatal("stale result or an unrelated key changed the preview")
	}
	send(t, s, "kkkkjjjjkkkkj")
	awaitState(t, s, func(state State) bool {
		return state.Cursor == 1 && state.PreviewContent != nil && state.PreviewContent.Text == "# Second file"
	})
	writeFixture(t, filepath.Join(dir, "b.md"), "# Updated after refresh")
	send(t, s, "R")
	awaitState(t, s, func(state State) bool {
		return !state.Busy && state.PreviewContent != nil && state.PreviewContent.Text == "# Updated after refresh"
	})
	filterName(t, s, "no-such-file")
	awaitState(t, s, func(state State) bool { return len(state.Entries) == 0 && state.PreviewContent == nil })
	if updates.Load() == 0 {
		t.Fatal("native host was not notified about preview changes")
	}
	select {
	case <-s.Done():
		t.Fatal("preview interaction closed the file manager")
	case <-time.After(time.Millisecond):
	}
}

func TestPreviewSettingPreservesFileOperationsAndResumesCurrentSelection(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, "a.md"), "# First file")
	writeFixture(t, filepath.Join(dir, "b.md"), "# Second file")
	s := New(Options{
		Directory: dir, NativePreview: true, PreviewDisabled: true,
		Connect: func(context.Context) (*FS, error) { return Local(), nil },
	})
	t.Cleanup(func() { _ = s.Close(); <-s.Done() })
	state := awaitState(t, s, func(state State) bool { return !state.Busy && state.Path == dir })
	if !state.PreviewDisabled || state.PreviewContent != nil || state.Preview != "" {
		t.Fatal("a disabled file manager loaded a preview on startup")
	}
	send(t, s, " jy")
	state = awaitState(t, s, func(state State) bool {
		return state.Cursor == 1 && len(state.Selected) == 1 && state.Clipboard == 1
	})
	if state.PreviewContent != nil {
		t.Fatal("file selection started a preview while disabled")
	}
	s.SetPreviewEnabled(true)
	state = awaitState(t, s, func(state State) bool {
		return state.PreviewContent != nil && state.PreviewContent.Text == "# Second file"
	})
	if state.PreviewDisabled || state.Path != dir || state.Cursor != 1 || len(state.Selected) != 1 || state.Clipboard != 1 {
		t.Fatal("enabling previews changed file operations or previewed the wrong file")
	}
	s.SetPreviewEnabled(false)
	state = awaitState(t, s, func(state State) bool { return state.PreviewDisabled && state.PreviewContent == nil })
	if state.Preview != "" {
		t.Fatal("disabling previews retained text content")
	}
	// Refresh and cursor movement still work, without restoring a preview.
	send(t, s, "R")
	awaitState(t, s, func(state State) bool { return !state.Busy && len(state.Selected) == 0 })
	send(t, s, "k")
	state = awaitState(t, s, func(state State) bool { return state.Cursor == 0 })
	if !state.PreviewDisabled || state.PreviewContent != nil {
		t.Fatal("refresh or navigation re-enabled previews")
	}
	// Several immediate changes coalesce to the latest preference.
	s.SetPreviewEnabled(true)
	s.SetPreviewEnabled(false)
	s.SetPreviewEnabled(true)
	state = awaitState(t, s, func(state State) bool {
		return !state.PreviewDisabled && state.PreviewContent != nil && state.PreviewContent.Text == "# First file"
	})
	if state.Clipboard != 1 || state.Path != dir {
		t.Fatal("preview changes cleared the clipboard or changed the directory")
	}
}

func TestDisablingPreviewCancelsPendingRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.md")
	writeFixture(t, path, "# Notes")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Session{ctx: ctx, preview: make(chan previewRequest, 1)}
	m := &model{
		State: State{Entries: []domain.FileEntry{{Name: "notes.md", Path: path, Size: info.Size()}}},
		fs:    Local(),
	}
	s.requestPreview(m)
	request := <-s.preview
	m.PreviewDisabled = true
	s.requestPreview(m)
	if request.ctx.Err() != context.Canceled || m.PreviewContent != nil || m.Preview != "" ||
		m.previewSequence == request.sequence || m.previewCancel != nil {
		t.Fatal("disabling previews did not cancel and invalidate the pending read")
	}
	s.requestPreview(m)
	select {
	case <-s.preview:
		t.Fatal("a disabled file manager queued another read")
	default:
	}
	if _, _, width := s.columnWidths(120, true); width != 0 {
		t.Fatal("the terminal renderer retained a preview column while disabled")
	}
}
