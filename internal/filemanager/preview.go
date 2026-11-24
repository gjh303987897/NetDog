package filemanager

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"netdog/internal/domain"
)

const (
	ImagePreviewLimit     = 20 << 20
	ImagePreviewPixels    = 24_000_000
	imagePreviewDimension = 1600
	directoryPreviewLimit = 200
)

type PreviewKind string

const (
	PreviewLoading     PreviewKind = "loading"
	PreviewDirectory   PreviewKind = "directory"
	PreviewText        PreviewKind = "text"
	PreviewMarkdown    PreviewKind = "markdown"
	PreviewImage       PreviewKind = "image"
	PreviewPDF         PreviewKind = "pdf"
	PreviewJSON        PreviewKind = "json"
	PreviewJSONLines   PreviewKind = "json-lines"
	PreviewLog         PreviewKind = "log"
	PreviewTable       PreviewKind = "table"
	PreviewArchive     PreviewKind = "archive"
	PreviewUnavailable PreviewKind = "unavailable"
)

// Preview is immutable after publication. Images are decoded and reduced on the
// file worker, never in a UI frame. Message is a translatable host message.
type Preview struct {
	Kind                  PreviewKind
	Path, Name            string
	Text, Message         string
	Image                 image.Image
	Progress              *PreviewProgress
	PDF                   []byte
	PDFPage, PDFPageCount int
	Width, Height         int
	Format                string
	Truncated             bool
	Warning               string
	Formatted             string
	JSON                  []*JSONNode
	Table                 *PreviewTableData
	Archive               []ArchiveEntry
	Tail                  bool
}

func (f *FS) readPreview(ctx context.Context, name string, limit int64, counter io.Writer) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	in, err := f.openContext(ctx, name)
	if err != nil {
		return nil, false, err
	}
	defer in.Close()
	// Close only this reader on cancellation. An in-flight synchronous SFTP
	// request may finish first; later chunks will not be read. The shared file
	// connection and terminal transport stay open.
	stop := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stop()
	var reader io.Reader = io.LimitReader(&contextReader{ctx, in}, limit+1)
	if counter != nil {
		reader = io.TeeReader(reader, counter)
	}
	data, err := io.ReadAll(reader)
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if err != nil {
		return nil, false, err
	}
	truncated := int64(len(data)) > limit
	if truncated {
		data = data[:limit]
	}
	return data, truncated, nil
}

func (f *FS) previewText(ctx context.Context, name string) (string, bool, error) {
	data, truncated, err := f.readPreview(ctx, name, PreviewLimit, nil)
	if err != nil {
		return "", false, err
	}
	text, err := previewUTF8(data, truncated)
	return text, truncated, err
}

func previewUTF8(data []byte, truncated bool) (string, error) {
	// A bounded prefix can end in the middle of a UTF-8 rune.
	if truncated && len(data) > 0 {
		start := len(data) - 1
		for start > 0 && !utf8.RuneStart(data[start]) && len(data)-start < utf8.UTFMax {
			start--
		}
		if !utf8.FullRune(data[start:]) {
			data = data[:start]
		}
	}
	if !utf8.Valid(data) || bytes.ContainsRune(data, '\x00') {
		return "", fmt.Errorf("binary file")
	}
	return string(data), nil
}

func (f *FS) loadPreview(ctx context.Context, name string, hidden bool, order domain.FileSort) (*Preview, error) {
	return f.LoadPreview(ctx, name, hidden, order, false)
}

// LoadPreview reads and decodes bounded content for a file or directory.
// Call it off the UI thread.
func (f *FS) LoadPreview(ctx context.Context, name string, hidden bool, order domain.FileSort, logHead bool) (*Preview, error) {
	p, err := f.readPreviewContent(ctx, name, hidden, order, logHead, nil)
	if err != nil {
		return p, err
	}
	return renderInitialPDFPage(ctx, p)
}

// LoadRemotePreview owns a fresh file connection. Closing it interrupts pending
// SFTP requests without affecting the directory browser or the shell.
func LoadRemotePreview(ctx context.Context, connect func(context.Context) (*FS, error), name string, hidden bool, order domain.FileSort, logHead bool, progress *PreviewProgress) (*Preview, error) {
	p, err := readRemotePreviewContent(ctx, connect, name, hidden, order, logHead, progress)
	if err != nil {
		return p, err
	}
	if p.Kind == PreviewPDF {
		progress.renderPDF()
	}
	return renderInitialPDFPage(ctx, p)
}

func readRemotePreviewContent(ctx context.Context, connect func(context.Context) (*FS, error), name string, hidden bool, order domain.FileSort, logHead bool, progress *PreviewProgress) (*Preview, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	fs, err := connect(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer fs.Close()
	stop := context.AfterFunc(ctx, func() { _ = fs.Close() })
	defer stop()
	p, err := fs.readPreviewContent(ctx, name, hidden, order, logHead, progress)
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	return p, err
}

func (f *FS) readPreviewContent(ctx context.Context, name string, hidden bool, order domain.FileSort, logHead bool, progress *PreviewProgress) (*Preview, error) {
	p := &Preview{Path: name, Name: f.Base(name), Kind: PreviewUnavailable}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	info, err := f.Lstat(name)
	if err != nil {
		return p, err
	}
	if info.IsDir() {
		entries, err := f.List(name)
		if err != nil {
			return p, err
		}
		entries = domain.FileEntries(entries, "", hidden, order)
		p.Kind, p.Truncated = PreviewDirectory, len(entries) > directoryPreviewLimit
		var text strings.Builder
		for _, entry := range entries[:min(len(entries), directoryPreviewLimit)] {
			text.WriteString(entryText(entry))
			text.WriteByte('\n')
		}
		p.Text = text.String()
		return p, ctx.Err()
	}
	if !info.Mode().IsRegular() {
		p.Message = "No preview for symbolic links or special files."
		return p, nil
	}
	ext := strings.ToLower(path.Ext(name))
	if format := archiveFormat(name); format != "" {
		return f.archivePreview(ctx, p, info.Size(), format)
	}
	if isCompressedLog(name) {
		return f.compressedLogPreview(ctx, p)
	}
	if isLogFile(name) {
		p.Kind, p.Tail = PreviewLog, !logHead
		text, truncated, err := f.logPreviewText(ctx, name, info.Size(), !logHead)
		if err != nil {
			if ctx.Err() != nil {
				return p, ctx.Err()
			}
			p.Kind, p.Message = PreviewUnavailable, "No text preview for this file."
			return p, nil
		}
		p.Text, p.Truncated = text, truncated
		return p, nil
	}
	switch ext {
	case ".pdf":
		return f.readPDFPreview(ctx, p, info.Size(), progress)
	case ".heic", ".heif":
		return f.heifPreview(ctx, p, info.Size(), ext[1:])
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		if info.Size() > ImagePreviewLimit {
			p.Message = imagePreviewTooLarge
			return p, nil
		}
		data, truncated, err := f.readPreview(ctx, name, ImagePreviewLimit, nil)
		if err != nil {
			return p, err
		}
		if truncated {
			p.Message = imagePreviewTooLarge
			return p, nil
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			p.Message = "This image could not be decoded."
			return p, nil
		}
		// HEIC's decoder also registers with image. Keep its tighter coded
		// frame limits when a file has been given a different extension.
		if format == "heic" {
			return decodeHEIFPreview(ctx, p, data, format)
		}
		if !imagePreviewSizeOK(cfg.Width, cfg.Height) {
			p.Message = imagePreviewTooLarge
			return p, nil
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			p.Message = "This image could not be decoded."
			return p, nil
		}
		if err := ctx.Err(); err != nil {
			return p, err
		}
		scaled := previewThumbnail(img, cfg.Width, cfg.Height)
		orientation := jpegOrientation(data)
		scaled = orientPreview(scaled, orientation)
		p.Kind, p.Image, p.Width, p.Height, p.Format = PreviewImage, scaled, cfg.Width, cfg.Height, format
		if orientation >= 5 {
			p.Width, p.Height = p.Height, p.Width
		}
		return p, ctx.Err()
	default:
		text, truncated, err := f.previewText(ctx, name)
		if err != nil {
			if ctx.Err() != nil {
				return p, ctx.Err()
			}
			p.Message = "No text preview for this file."
			return p, nil
		}
		p.Kind, p.Text, p.Truncated = PreviewText, text, truncated
		switch ext {
		case ".md", ".markdown", ".mdown", ".mkd":
			p.Kind = PreviewMarkdown
		case ".json", ".webmanifest":
			p.Kind = PreviewJSON
			p.parseJSON(false)
		case ".jsonl", ".ndjson":
			p.Kind = PreviewJSONLines
			p.parseJSON(true)
		case ".csv", ".tsv":
			p.Kind = PreviewTable
			p.parseTable(ext == ".tsv")
		}
		return p, nil
	}
}

func imagePreviewSizeOK(w, h int) bool {
	return w > 0 && h > 0 && w <= ImagePreviewPixels/h
}

func previewThumbnail(img image.Image, w, h int) *image.RGBA {
	if max(w, h) > imagePreviewDimension {
		scale := float64(imagePreviewDimension) / float64(max(w, h))
		w, h = max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	}
	// Retain only a bounded, premultiplied bitmap for native drawing.
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), img, img.Bounds(), draw.Src, nil)
	return scaled
}

// Read only the EXIF orientation tag; offsets and counts remain bounded by the
// APP1 segment. No embedded thumbnails or external metadata are followed.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xff {
			break
		}
		marker := data[i+1]
		if marker == 0xff {
			i++
			continue
		}
		if marker == 0xda || marker == 0xd9 {
			break
		}
		length := int(binary.BigEndian.Uint16(data[i+2:]))
		if length < 2 || length > len(data)-i-2 {
			break
		}
		segment := data[i+4 : i+2+length]
		i += 2 + length
		if marker != 0xe1 || len(segment) < 14 || string(segment[:6]) != "Exif\x00\x00" {
			continue
		}
		tiff := segment[6:]
		var order binary.ByteOrder
		switch string(tiff[:2]) {
		case "II":
			order = binary.LittleEndian
		case "MM":
			order = binary.BigEndian
		default:
			continue
		}
		if order.Uint16(tiff[2:]) != 42 {
			continue
		}
		offset := uint64(order.Uint32(tiff[4:]))
		if offset+2 > uint64(len(tiff)) {
			continue
		}
		count := int(order.Uint16(tiff[offset:]))
		for entry := int(offset) + 2; count > 0 && entry+12 <= len(tiff); entry, count = entry+12, count-1 {
			tag := tiff[entry : entry+12]
			if order.Uint16(tag) == 0x112 && order.Uint16(tag[2:]) == 3 && order.Uint32(tag[4:]) == 1 {
				if orientation := int(order.Uint16(tag[8:])); orientation >= 1 && orientation <= 8 {
					return orientation
				}
			}
		}
	}
	return 1
}

func orientPreview(src *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			from, to := src.PixOffset(x, y), dst.PixOffset(dx, dy)
			copy(dst.Pix[to:to+4], src.Pix[from:from+4])
		}
	}
	return dst
}
