package app

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
	"netdog/internal/testutil/pdftest"
	"netdog/internal/testutil/sshtest"
	sftptransport "netdog/internal/transport/sftp"
)

type previewTestReader struct {
	io.ReaderAt
	started chan<- struct{}
	release <-chan struct{}
	ctx     context.Context
}

func (r previewTestReader) ReadAt(p []byte, off int64) (int, error) {
	select {
	case r.started <- struct{}{}:
	default:
	}
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-r.release:
		return r.ReaderAt.ReadAt(p, off)
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case <-timer.C:
		return 0, errors.New("test did not release the remote PDF read")
	}
}

type previewTestFiles struct {
	sftp.FileReader
	started chan<- struct{}
	release <-chan struct{}
}

func (f previewTestFiles) Fileread(req *sftp.Request) (io.ReaderAt, error) {
	reader, err := f.FileReader.Fileread(req)
	if err == nil && req.Filepath == "/report.PDF" {
		reader = previewTestReader{ReaderAt: reader, started: f.started, release: f.release, ctx: req.Context()}
	}
	return reader, err
}

func TestSFTPBrowserPDFPreviewWithSlowRead(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	allowReads := sync.OnceFunc(func() { close(release) })
	files := sftp.InMemHandler()
	files.FileGet = previewTestFiles{FileReader: files.FileGet, started: started, release: release}
	server := sshtest.StartWithSFTP(t, "preview-test", files)
	t.Cleanup(allowReads)
	writer, err := sftptransport.Dial(t.Context(), server.Host, "", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	document := pdftest.Document(1 << 20) // The old 1 MiB read omitted every page.
	for name, data := range map[string][]byte{
		"/report.PDF": document, "/notes.txt": []byte("Readable notes."), "/broken.pdf": []byte("%PDF-1.4\n"),
	} {
		if err := writer.Write(name, data); err != nil {
			t.Fatal(err)
		}
	}

	a := New()
	a.Hosts = []domain.Host{server.Host}
	a.Settings.VerifyHostKeys = false
	a.OpenSFTP(server.Host.ID)
	t.Cleanup(a.CloseAll)
	waitSSHState(t, a, func() bool { return !a.sftpLoading && len(a.sftpEntries) == 3 })
	tt := ui.NewTester(a.View, 1180, 760)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(a.T(label)); err != nil {
			t.Fatal(err)
		}
	}
	waitRead := func() {
		t.Helper()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("SFTP browser did not start reading the PDF")
		}
	}
	waitPreview := func(ready func(*filemanager.Preview) bool) *filemanager.Preview {
		t.Helper()
		var preview *filemanager.Preview
		waitSSHState(t, a, func() bool {
			preview = a.sftpPreview
			return preview != nil && ready(preview)
		})
		tt.Frame()
		return preview
	}

	click("report.PDF")
	waitRead()
	tt.Frame()
	if !tt.HasText(a.T("Loading preview…")) {
		t.Fatal("preview did not show loading while the server was blocked")
	}
	for _, control := range []string{"notes.txt", "Download", "Up", "Close"} {
		if _, ok := tt.Find(a.T(control)); !ok {
			t.Fatalf("%s disappeared while the preview was loading", control)
		}
	}
	click("Cancel")
	if !tt.HasText(a.T("Preview canceled.")) {
		t.Fatal("the cancel button did not end the loading state")
	}

	click("Refresh preview")
	waitRead()
	click("notes.txt")
	waitPreview(func(p *filemanager.Preview) bool { return p.Kind == filemanager.PreviewText && p.Name == "notes.txt" })
	if !tt.HasText("Readable notes.") {
		t.Fatal("preview of the new selection did not load")
	}
	allowReads()

	click("report.PDF")
	first := waitPreview(func(p *filemanager.Preview) bool {
		return p.Kind != filemanager.PreviewLoading && p.Name == "report.PDF"
	})
	if first.Image == nil || first.PDFPageCount != 2 || len(first.PDF) != len(document) || tt.HasText("%PDF-1.4") {
		t.Fatalf("failed to render the full PDF: kind=%s, message=%q, pages=%d, bytes=%d",
			first.Kind, first.Message, first.PDFPageCount, len(first.PDF))
	}
	if err := writer.Remove("/report.PDF", false); err != nil {
		t.Fatal(err)
	}
	click("Next page")
	second := waitPreview(func(p *filemanager.Preview) bool { return p.Kind != filemanager.PreviewLoading })
	if second.Image == nil || second.PDFPage != 1 || second.PDFPageCount != 2 ||
		second.Image.Bounds().Dx() <= second.Image.Bounds().Dy() || !tt.HasText(a.T("Page %d of %d", 2, 2)) {
		t.Fatal("next page was not rendered from the already downloaded PDF")
	}

	click("broken.pdf")
	broken := waitPreview(func(p *filemanager.Preview) bool {
		return p.Kind != filemanager.PreviewLoading && p.Name == "broken.pdf"
	})
	if broken.Image != nil || !tt.HasText(a.T("This PDF could not be opened.")) {
		t.Fatal("a broken PDF must show an error without displaying its raw bytes")
	}
}
