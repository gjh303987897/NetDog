package filemanager

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/gen2brain/h265/heic"
)

// A small PDF with different page sizes and fills, including its cross-reference table.
func pdfFixture() []byte {
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 200] /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Contents 6 0 R >>",
	}
	for _, content := range []string{"1 0 0 rg 0 0 100 200 re f\n", "0 0 1 rg 0 0 200 100 re f\n"} {
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	}
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return pdf.Bytes()
}

func TestPDFPreviewRendersBoundedPage(t *testing.T) {
	bitmap, pageCount, err := renderPDFPage(t.Context(), pdfFixture(), 1)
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
	if err := raw.Write("/report.PDF", pdfFixture()); err != nil {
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
