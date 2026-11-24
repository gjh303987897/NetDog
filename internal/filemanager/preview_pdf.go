package filemanager

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"io"
	"runtime"
	"time"

	pdferrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const (
	pdfPreviewLimit = 20 << 20
	pdfOpenError    = "This PDF could not be opened."
	pdfLocked       = "This PDF is locked. Download it to open it with a password."
	pdfPageError    = "This PDF page could not be rendered."
)

// Share compiled code, but give each render its own bounded, cancellable
// runtime. Only one page renders at a time across all file-manager sessions.
var pdfCompilation = wazero.NewCompilationCache()
var pdfRenderSlot = make(chan struct{}, 1)

func (f *FS) readPDFPreview(ctx context.Context, p *Preview, size int64, progress *PreviewProgress) (*Preview, error) {
	const tooLarge = "This PDF exceeds the 20 MiB preview limit."
	if size > pdfPreviewLimit {
		p.Message = tooLarge
		return p, nil
	}
	data, truncated, err := f.readPreview(ctx, p.Path, pdfPreviewLimit, progress.trackRead(size))
	if err != nil {
		return p, err
	}
	if truncated {
		p.Message = tooLarge
		return p, nil
	}
	if int64(len(data)) < size {
		return p, io.ErrUnexpectedEOF
	}
	p.Kind, p.PDF = PreviewPDF, data
	return p, nil
}

func renderInitialPDFPage(ctx context.Context, p *Preview) (*Preview, error) {
	// On iOS the view tries PDFKit first and requests a bitmap if needed.
	if p.Kind != PreviewPDF || runtime.GOOS == "ios" {
		return p, nil
	}
	return RenderPDFPreview(ctx, p, 0)
}

// RenderPDFPreview renders a zero-based page from previously loaded PDF bytes.
func RenderPDFPreview(ctx context.Context, source *Preview, page int) (*Preview, error) {
	// Bound the rendering cost independently of the time allowed to read a
	// remote file.
	renderCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	p := &Preview{Kind: PreviewPDF, Path: source.Path, Name: source.Name, PDF: source.PDF, PDFPage: page, PDFPageCount: source.PDFPageCount}
	bitmap, count, err := renderPDFPage(renderCtx, source.PDF, page)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	p.PDFPageCount = max(p.PDFPageCount, count)
	switch {
	case err == nil:
		p.Image = bitmap
	case errors.Is(err, pdferrors.ErrPassword):
		p.Message = pdfLocked
	case renderCtx.Err() != nil:
		p.Message = pdfPageError
	case p.PDFPageCount > 0:
		p.Message = pdfPageError
	default:
		p.Message = pdfOpenError
	}
	return p, nil
}

func renderPDFPage(ctx context.Context, data []byte, index int) (image.Image, int, error) {
	select {
	case pdfRenderSlot <- struct{}{}:
		defer func() { <-pdfRenderSlot }()
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	pool, err := webassembly.Init(webassembly.Config{
		Context: ctx, MaxTotal: 1, FSConfig: wazero.NewFSConfig(),
		Stdout: io.Discard, Stderr: io.Discard,
		// The interpreter keeps startup short and works on mobile, where
		// generating executable code is restricted.
		RuntimeConfig: wazero.NewRuntimeConfigInterpreter().WithCompilationCache(pdfCompilation).
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithMemoryLimitPages(2048). // 128 MiB of guest memory.
			WithCloseOnContextDone(true),
	})
	if err != nil {
		return nil, 0, err
	}
	defer pool.Close()
	worker, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer worker.Close()

	doc, err := worker.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, 0, err
	}
	pages, err := worker.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, 0, err
	}
	if index < 0 || index >= pages.PageCount {
		return nil, pages.PageCount, errors.New("PDF page index out of range")
	}
	page, err := worker.RenderPageInPixels(&requests.RenderPageInPixels{
		Page:  requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: index}},
		Width: imagePreviewDimension, Height: imagePreviewDimension,
	})
	if err != nil {
		return nil, pages.PageCount, err
	}
	defer page.Cleanup()
	// The renderer exposes guest memory. Copy it before closing the runtime.
	src := page.Result.RenderedImage
	bitmap := image.NewRGBA(src.Bounds())
	draw.Draw(bitmap, bitmap.Bounds(), src, src.Bounds().Min, draw.Src)
	return bitmap, pages.PageCount, nil
}
