package filemanager

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/gen2brain/h265/heic"

	"netdog/internal/testutil/pdftest"
)

func TestPDFPreviewRendersBoundedPage(t *testing.T) {
	bitmap, pageCount, err := renderPDFPage(t.Context(), pdftest.Document(0), 1)
	if err != nil || bitmap == nil || pageCount != 2 {
		t.Fatalf("interpreter render: %v, pages %d", err, pageCount)
	}
	bounds := bitmap.Bounds()
	if bounds.Dx() != imagePreviewDimension || bounds.Dy() != imagePreviewDimension/2 {
		t.Fatalf("page bitmap has wrong dimensions: %v", bounds)
	}
	if r, g, b, _ := bitmap.At(bounds.Dx()/2, bounds.Dy()/2).RGBA(); r != 0 || g != 0 || b != 0xffff {
		t.Fatalf("page pixel did not survive render cleanup: %d, %d, %d", r, g, b)
	}
}

func TestPDFPreviewPageChangeReusesSFTPBytes(t *testing.T) {
	fs, raw := remoteFixture(t)
	if err := raw.Write("/report.PDF", pdftest.Document(0)); err != nil {
		t.Fatal(err)
	}
	s := New(Options{
		Directory: "/", NativePreview: true,
		Connect: func(context.Context) (*FS, error) { return fs, nil },
	})
	t.Cleanup(func() { _ = s.Close(); <-s.Done() })
	first := awaitState(t, s, func(state State) bool {
		return state.PreviewContent != nil && state.PreviewContent.Kind == PreviewPDF
	}).PreviewContent
	if first.PDFPageCount == 0 && first.Message == "" { // iOS normally uses PDFKit.
		s.ShowPDFPage(first, 0)
		first = awaitState(t, s, func(state State) bool {
			return state.PreviewContent != nil && state.PreviewContent.Image != nil
		}).PreviewContent
	}
	if first.Image == nil || first.PDFPage != 0 || first.PDFPageCount != 2 {
		t.Fatalf("first page: %v, page %d of %d", first.Message, first.PDFPage, first.PDFPageCount)
	}
	if err := raw.Remove("/report.PDF", false); err != nil {
		t.Fatal(err)
	}
	s.ShowPDFPage(first, 1)
	second := awaitState(t, s, func(state State) bool {
		return state.PreviewContent != nil && state.PreviewContent.Kind == PreviewPDF && state.PreviewContent.PDFPage == 1
	}).PreviewContent
	if second.Image == nil || second.PDFPageCount != 2 || second.Image.Bounds().Dx() <= second.Image.Bounds().Dy() {
		t.Fatalf("second page: %v, page %d of %d", second.Message, second.PDFPage, second.PDFPageCount)
	}
	s.SetPreviewEnabled(false)
	awaitState(t, s, func(state State) bool { return state.PreviewDisabled && state.PreviewContent == nil })
	s.ShowPDFPage(second, 0)
	s.SetPreviewEnabled(true)
	awaitState(t, s, func(state State) bool {
		return !state.PreviewDisabled && state.PreviewContent != nil && state.PreviewContent.Kind == PreviewUnavailable
	})
}

func TestHEIFPreviewDecodesPrimaryImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			img.SetRGBA(x, y, color.RGBA{R: 220, G: 50, B: 20, A: 255})
		}
	}
	var file bytes.Buffer
	if err := heic.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct{ name, format string }{
		{"photo.HEIC", "heic"}, {"photo.heif", "heif"}, {"misnamed.png", "heic"},
	} {
		p := loadFixturePreview(t, fixture.name, file.String())
		if p.Kind != PreviewImage || p.Image == nil || p.Width != 64 || p.Height != 32 || p.Format != fixture.format {
			t.Fatalf("%s preview failed: %+v", fixture.name, p)
		}
		r, g, b, a := p.Image.At(32, 16).RGBA()
		if r < 3*g || g <= b || a != 0xffff {
			t.Fatalf("wrong primary image color: %d, %d, %d, %d", r, g, b, a)
		}
	}
	if p := loadFixturePreview(t, "broken.heic", "this is not a HEIC"); p.Kind != PreviewUnavailable {
		t.Fatal("corrupt HEIC did not show the unavailable preview")
	}
}
