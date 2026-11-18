package filemanager

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
)

const compressedLogReadLimit = 1 << 20

func isCompressedLog(name string) bool {
	base, compressed := strings.CutSuffix(strings.ToLower(path.Base(name)), ".gz")
	if !compressed {
		return false
	}
	if isLogFile(base) {
		return true
	}
	// System logs are also rotated as syslog.1.gz and messages-20261118.gz.
	if i := strings.LastIndexAny(base, ".-"); i >= 0 && isLogFile(base[:i]) {
		_, err := strconv.ParseUint(base[i+1:], 10, 32)
		return err == nil
	}
	return false
}

func (f *FS) compressedLogPreview(ctx context.Context, p *Preview) (*Preview, error) {
	in, err := f.openContext(ctx, p.Path)
	if err != nil {
		return p, err
	}
	defer in.Close()
	stop := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stop()

	p.Message = "This compressed log could not be read as text."
	reader := &scanReader{ctx: ctx, reader: in, remaining: compressedLogReadLimit}
	gz, err := gzip.NewReader(reader)
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	if err != nil {
		if errors.Is(err, errPreviewReadLimit) {
			p.Message = "The compressed log exceeded its reading limit."
		}
		return p, nil
	}
	defer gz.Close()
	data, err := io.ReadAll(io.LimitReader(&contextReader{ctx, gz}, PreviewLimit+1))
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	limited := errors.Is(err, errPreviewReadLimit)
	if err != nil && !limited {
		return p, nil
	}
	if limited && len(data) == 0 {
		p.Message = "The compressed log exceeded its reading limit."
		return p, nil
	}
	truncated := limited || len(data) > PreviewLimit
	text, err := previewUTF8(data[:min(len(data), PreviewLimit)], truncated)
	if err != nil {
		return p, nil
	}
	p.Kind, p.Format, p.Text, p.Truncated, p.Message = PreviewLog, "gzip", text, truncated, ""
	return p, nil
}
