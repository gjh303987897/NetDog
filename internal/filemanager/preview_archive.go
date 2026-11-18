package filemanager

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-compressions/xz"
	"github.com/klauspost/compress/zstd"
)

const (
	PreviewArchiveEntries = 500
	archiveScanLimit      = 32 << 20
	archiveDecoderLimit   = 64 << 20
	zipDirectoryLimit     = 4 << 20
	zipDirectoryEntries   = 20000
)

// ArchiveEntry describes metadata only. Previewing never extracts a member,
// follows its links, or interprets a member name as a local filesystem path.
type ArchiveEntry struct {
	Name string
	Size uint64
	Kind string
}

func archiveFormat(name string) string {
	name = strings.ToLower(name)
	switch {
	case strings.HasSuffix(name, ".zip"):
		return "zip"
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(name, ".tar.zst"), strings.HasSuffix(name, ".tzst"):
		return "tar.zst"
	case strings.HasSuffix(name, ".tar.xz"), strings.HasSuffix(name, ".txz"):
		return "tar.xz"
	case strings.HasSuffix(name, ".tar"):
		return "tar"
	default:
		return ""
	}
}

var errPreviewReadLimit = errors.New("preview read limit")

// scanReader bounds both compressed reads and decompressed traversal, and
// reports a limit instead of EOF so a partial archive is never called complete.
type scanReader struct {
	ctx       context.Context
	reader    io.Reader
	remaining int64
}

func (r *scanReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.remaining <= 0 {
		return 0, errPreviewReadLimit
	}
	p = p[:min(int64(len(p)), r.remaining)]
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func (f *FS) archivePreview(ctx context.Context, p *Preview, size int64, format string) (*Preview, error) {
	p.Kind, p.Format = PreviewArchive, format
	in, err := f.openContext(ctx, p.Path)
	if err != nil {
		return p, err
	}
	defer in.Close()
	stop := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stop()
	if format == "zip" {
		at, ok := in.(io.ReaderAt)
		if !ok {
			err = errors.New("archive does not support ranged reads")
		} else {
			p.Archive, p.Truncated, err = zipPreview(ctx, at, size)
		}
	} else {
		var reader io.Reader = &scanReader{ctx: ctx, reader: in, remaining: archiveScanLimit}
		switch format {
		case "tar.gz":
			var gz *gzip.Reader
			gz, err = gzip.NewReader(reader)
			if err == nil {
				defer gz.Close()
				reader = gz
			}
		case "tar.zst":
			var decoder *zstd.Decoder
			decoder, err = zstd.NewReader(reader, zstd.WithDecoderConcurrency(1),
				zstd.WithDecoderMaxMemory(archiveDecoderLimit), zstd.WithDecoderMaxWindow(archiveDecoderLimit))
			if err == nil {
				defer decoder.Close()
				reader = decoder
			}
		case "tar.xz":
			reader, err = (xz.ReaderConfig{MaxDictionary: archiveDecoderLimit}).NewReader(bufio.NewReaderSize(reader, 32<<10))
		}
		if err == nil && format != "tar" {
			reader = &scanReader{ctx: ctx, reader: reader, remaining: archiveScanLimit}
		}
		if err == nil {
			tr := tar.NewReader(reader)
			for {
				header, nextErr := tr.Next()
				if nextErr == io.EOF {
					break
				}
				if nextErr != nil {
					err = nextErr
					break
				}
				if len(p.Archive) == PreviewArchiveEntries {
					p.Truncated = true
					break
				}
				kind := "file"
				switch header.Typeflag {
				case tar.TypeDir:
					kind = "directory"
				case tar.TypeSymlink, tar.TypeLink:
					kind = "link"
				case tar.TypeReg, tar.TypeRegA:
				default:
					kind = "special"
				}
				p.Archive = append(p.Archive, ArchiveEntry{Name: header.Name, Size: uint64(max(0, header.Size)), Kind: kind})
			}
		}
	}
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	if errors.Is(err, errPreviewReadLimit) {
		p.Truncated = true
		p.Warning = "Archive preview reached its reading limits. Only part of the directory is shown."
	} else if err != nil {
		// Do not present a partially parsed corrupt archive as a valid listing.
		p.Kind, p.Message, p.Archive = PreviewUnavailable, "This archive could not be read or is not supported.", nil
	}
	var text strings.Builder
	for _, entry := range p.Archive {
		name := entry.Name
		if entry.Kind == "directory" && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		fmt.Fprintf(&text, "%s · %d B\n", name, entry.Size)
	}
	p.Text = text.String()
	return p, nil
}

func readArchiveAt(ctx context.Context, reader io.ReaderAt, offset, size int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if offset < 0 || size < 0 || size > zipDirectoryLimit {
		return nil, errPreviewReadLimit
	}
	buf := make([]byte, size)
	_, err := reader.ReadAt(buf, offset)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return buf, err
}

// zipPreview fetches the bounded central directory, not member contents.
// Feed that metadata to Go's ZIP parser with a small synthetic end record.
// This bounds allocations from untrusted record counts before NewReader and
// avoids downloading a large ZIP over SFTP just to display its file names.
func zipPreview(ctx context.Context, reader io.ReaderAt, size int64) ([]ArchiveEntry, bool, error) {
	if size < 22 {
		return nil, false, zip.ErrFormat
	}
	tailSize := min(size, 65<<10)
	tail, err := readArchiveAt(ctx, reader, size-tailSize, tailSize)
	if err != nil {
		return nil, false, err
	}
	end := -1
	for i := len(tail) - 22; i >= 0; i-- {
		if bytes.Equal(tail[i:i+4], []byte{'P', 'K', 5, 6}) {
			if i+22+int(binary.LittleEndian.Uint16(tail[i+20:])) > len(tail) {
				return nil, false, zip.ErrFormat
			}
			end = i
			break
		}
	}
	if end < 0 {
		return nil, false, zip.ErrFormat
	}
	eocd := tail[end : end+22]
	if binary.LittleEndian.Uint16(eocd[4:]) != 0 || binary.LittleEndian.Uint16(eocd[6:]) != 0 {
		return nil, false, zip.ErrFormat // Multi-volume archives need other files.
	}
	count := uint64(binary.LittleEndian.Uint16(eocd[10:]))
	directorySize := uint64(binary.LittleEndian.Uint32(eocd[12:]))
	directoryEnd := size - tailSize + int64(end)
	if count == 0xffff || directorySize == 0xffffffff || binary.LittleEndian.Uint32(eocd[16:]) == 0xffffffff {
		locator, err := readArchiveAt(ctx, reader, directoryEnd-20, 20)
		if err != nil || !bytes.Equal(locator[:4], []byte{'P', 'K', 6, 7}) {
			return nil, false, zip.ErrFormat
		}
		if binary.LittleEndian.Uint32(locator[4:]) != 0 || binary.LittleEndian.Uint32(locator[16:]) != 1 {
			return nil, false, zip.ErrFormat
		}
		offset := binary.LittleEndian.Uint64(locator[8:])
		if offset > uint64(size-56) {
			return nil, false, zip.ErrFormat
		}
		record, err := readArchiveAt(ctx, reader, int64(offset), 56)
		if err != nil || !bytes.Equal(record[:4], []byte{'P', 'K', 6, 6}) {
			return nil, false, zip.ErrFormat
		}
		if binary.LittleEndian.Uint32(record[16:]) != 0 || binary.LittleEndian.Uint32(record[20:]) != 0 {
			return nil, false, zip.ErrFormat
		}
		count, directorySize = binary.LittleEndian.Uint64(record[32:]), binary.LittleEndian.Uint64(record[40:])
		directoryEnd = int64(offset)
	}
	if count > zipDirectoryEntries || directorySize > zipDirectoryLimit {
		return nil, true, errPreviewReadLimit
	}
	if directorySize > uint64(directoryEnd) || directoryEnd < 0 {
		return nil, false, zip.ErrFormat
	}
	directory, err := readArchiveAt(ctx, reader, directoryEnd-int64(directorySize), int64(directorySize))
	if err != nil {
		return nil, false, err
	}
	// Offsets of file contents are irrelevant: the preview never opens them.
	endRecord := make([]byte, 22)
	copy(endRecord, []byte{'P', 'K', 5, 6})
	binary.LittleEndian.PutUint16(endRecord[8:], uint16(count))
	binary.LittleEndian.PutUint16(endRecord[10:], uint16(count))
	binary.LittleEndian.PutUint32(endRecord[12:], uint32(directorySize))
	directory = append(directory, endRecord...)
	archive, err := zip.NewReader(bytes.NewReader(directory), int64(len(directory)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, false, err
	}
	entries := make([]ArchiveEntry, 0, min(len(archive.File), PreviewArchiveEntries))
	for _, file := range archive.File[:min(len(archive.File), PreviewArchiveEntries)] {
		kind := "file"
		if file.FileInfo().IsDir() {
			kind = "directory"
		} else if file.Mode().Type() != 0 {
			kind = "link"
		}
		entries = append(entries, ArchiveEntry{Name: file.Name, Size: file.UncompressedSize64, Kind: kind})
	}
	return entries, len(archive.File) > len(entries), ctx.Err()
}
