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
	started    chan<- struct{}
	release    <-chan struct{}
	ctx        context.Context
	pauseAfter int64
}

func (r previewTestReader) ReadAt(p []byte, off int64) (int, error) {
	if off < r.pauseAfter {
		return r.ReaderAt.ReadAt(p, off)
	}
	select {
	case r.started <- struct{}{}:
	default:
	}
	timer := time.NewTimer(30 * time.Second)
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
	started    chan<- struct{}
	release    <-chan struct{}
	pauseAfter int64
}

func (f previewTestFiles) Fileread(req *sftp.Request) (io.ReaderAt, error) {
	reader, err := f.FileReader.Fileread(req)
	if err == nil && req.Filepath == "/report.PDF" {
		reader = previewTestReader{
			ReaderAt: reader, started: f.started, release: f.release, ctx: req.Context(), pauseAfter: f.pauseAfter,
		}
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
	if len(a.recent.history) != 1 || a.recent.history[0] != hostConnectionRef(server.Host) {
		t.Fatalf("opening SFTP did not record the saved host: %v", a.recent.history)
	}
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
	if bar, ok := tt.AccessByRole(ui.RoleProgress, a.T("Reading remote PDF…")); !ok || bar.Now != 0 || bar.Bounds.W <= 0 {
		t.Fatalf("preview did not show an empty progress bar before the first bytes arrived: %+v", bar)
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
	if _, ok := tt.AccessByRole(ui.RoleProgress, a.T("Reading remote PDF…")); ok {
		t.Fatal("canceling left the PDF progress bar visible")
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
	wheel := func(page, dy int) {
		t.Helper()
		image, ok := tt.AccessByRole(ui.RoleImage, a.T("Page %d of %d", page, 2))
		if !ok || image.Bounds.W <= 0 || image.Bounds.H <= 0 {
			t.Fatalf("page %d has no preview image", page)
		}
		tt.Wheel(image.Bounds.X+image.Bounds.W/2, image.Bounds.Y+image.Bounds.H/2, 0, float32(dy))
	}
	wheel(1, -48)
	if current := waitPreview(func(*filemanager.Preview) bool { return true }); current != first {
		t.Fatal("scrolling up from the first page changed the preview")
	}
	wheel(1, 48)
	second := waitPreview(func(p *filemanager.Preview) bool { return p.Kind != filemanager.PreviewLoading })
	if second.Image == nil || second.PDFPage != 1 || second.PDFPageCount != 2 ||
		second.Image.Bounds().Dx() <= second.Image.Bounds().Dy() || !tt.HasText(a.T("Page %d of %d", 2, 2)) {
		t.Fatal("scrolling down did not render the next page from the already downloaded PDF")
	}
	wheel(2, 48)
	if current := waitPreview(func(*filemanager.Preview) bool { return true }); current != second {
		t.Fatal("scrolling down from the last page changed the preview")
	}
	wheel(2, -48)
	if previous := waitPreview(func(p *filemanager.Preview) bool { return p.Kind != filemanager.PreviewLoading }); previous.PDFPage != 0 || previous.Image == nil {
		t.Fatal("scrolling up did not restore the previous page")
	}

	click("broken.pdf")
	broken := waitPreview(func(p *filemanager.Preview) bool {
		return p.Kind != filemanager.PreviewLoading && p.Name == "broken.pdf"
	})
	if broken.Image != nil || !tt.HasText(a.T("This PDF could not be opened.")) {
		t.Fatal("a broken PDF must show an error without displaying its raw bytes")
	}
}

func TestFileManagerShortcutPreviewsSlowRemotePDF(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	allowReads := sync.OnceFunc(func() { close(release) })
	files := sftp.InMemHandler()
	files.FileGet = previewTestFiles{FileReader: files.FileGet, started: started, release: release, pauseAfter: 2 << 20}
	server := sshtest.StartWithSFTP(t, "file-manager-preview", files)
	t.Cleanup(allowReads)

	writer, err := sftptransport.Dial(t.Context(), server.Host, "", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	document := pdftest.Document(7 << 20)
	if err := writer.Write("/report.PDF", document); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()

	a := New()
	a.WindowOptions("linux")
	a.Hosts = []domain.Host{server.Host}
	a.Settings.VerifyHostKeys = false
	a.OpenHost(server.Host)
	t.Cleanup(a.CloseAll)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	tt := ui.NewTester(a.View, 1180, 760)
	tt.Frame()
	tt.Key(a.sidebarShortcutModifiers(), ui.KeyE)
	pane := waitManager(t, a, id)
	showFilePreview(t, tt, pane)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("shortcut file manager did not start reading the remote PDF")
	}

	// Pause after some bytes arrive so the real transfer stays below 100%.
	loading := waitFilePreview(t, tt, pane, filemanager.PreviewLoading)
	progress := loading.Progress.Snapshot()
	bar, ok := tt.AccessByRole(ui.RoleProgress, a.T("Reading remote PDF…"))
	if progress.Total != int64(len(document)) || progress.Read <= 0 || progress.Read >= progress.Total ||
		!ok || bar.Now != float64(progress.Read)/float64(progress.Total) || bar.Bounds.W <= 0 ||
		!tt.HasText(a.T("%s / %s · %d%%", formatBytes(progress.Read), formatBytes(progress.Total), progress.Read*100/progress.Total)) {
		t.Fatalf("preview did not show partial transfer progress: %+v, bar=%+v", progress, bar)
	}
	// Keep the read pending past the previous 15-second preview budget.
	time.Sleep(16 * time.Second)
	allowReads()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p := pane.session.CurrentPreview(); p != nil && p.Kind != filemanager.PreviewLoading {
			if p.Kind != filemanager.PreviewPDF || p.Image == nil || p.PDFPageCount != 2 || len(p.PDF) != len(document) {
				t.Fatalf("remote PDF did not render: kind=%s, message=%q, pages=%d, bytes=%d",
					p.Kind, p.Message, p.PDFPageCount, len(p.PDF))
			}
			tt.Frame()
			if _, ok := tt.Find(a.T("Next page")); !ok {
				t.Fatal("rendered PDF did not show its page controls")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("remote PDF preview remained in the loading state")
}

func TestFileManagerCancelSlowRemotePreviewReturnsToFileList(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	files := sftp.InMemHandler()
	files.FileGet = previewTestFiles{FileReader: files.FileGet, started: started, release: release}
	server := sshtest.StartWithSFTP(t, "file-manager-cancel", files)
	t.Cleanup(func() { close(release) })
	writer, err := sftptransport.Dial(t.Context(), server.Host, "", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	for name, data := range map[string][]byte{
		"/report.PDF": pdftest.Document(0), "/notes.txt": []byte("Preview after canceling."),
	} {
		if err := writer.Write(name, data); err != nil {
			t.Fatal(err)
		}
	}

	a := New()
	a.Settings.VerifyHostKeys = false
	a.Settings.FileManagerMode = domain.FileManagerGraphical
	a.Hosts = []domain.Host{server.Host}
	a.OpenHost(server.Host)
	t.Cleanup(a.CloseAll)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	terminal := a.sessionConns[id]
	a.openFileManager(id)
	pane := waitManager(t, a, id)
	tt := ui.NewTester(a.View, 1320, 820)
	tt.Frame()
	actions, actionsOK := tt.Find(a.T("File actions"))
	transfers, transfersOK := tt.Find(a.T("Transfers"))
	preview, previewOK := tt.Find(a.T("Show preview"))
	if !actionsOK || !transfersOK || !previewOK || actions.Y != transfers.Y || transfers.Y != preview.Y ||
		actions.X+actions.W > transfers.X || transfers.X+transfers.W > preview.X {
		t.Fatalf("file actions, transfers and preview are not beside each other: %+v, %+v, %+v", actions, transfers, preview)
	}
	if err := tt.Click(a.T("Select %s", "report.PDF")); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return pane.session.Snapshot().Selected["/report.PDF"] })
	showFilePreview(t, tt, pane)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("file manager did not start reading the remote PDF")
	}
	tt.Frame()
	if err := tt.Click(a.T("Cancel")); err != nil {
		t.Fatal(err)
	}
	waitFilePreviewDisabled(t, pane)
	tt.Frame()
	if state := pane.session.Snapshot(); pane.previewOpen || !state.Selected["/report.PDF"] ||
		!tt.Focused(a.T("File list")) || a.sessionConns[id] != terminal {
		t.Fatalf("canceling did not restore the selected file list and leave SSH connected: %+v", state)
	}
	if err := tt.Click("notes.txt"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool {
		entry, ok := pane.session.CurrentEntry()
		return ok && entry.Path == "/notes.txt"
	})
	// The original PDF is still stalled on the server. A new preview can
	// complete only after the old read has been interrupted on the client.
	showFilePreview(t, tt, pane)
	if p := waitFilePreview(t, tt, pane, filemanager.PreviewText); p.Text != "Preview after canceling." {
		t.Fatalf("a new preview did not complete after canceling: %+v", p)
	}
}

type gatedDirectoryListing struct {
	sftp.FileLister
	started chan<- struct{}
	release <-chan struct{}
}

func (f gatedDirectoryListing) Filelist(req *sftp.Request) (sftp.ListerAt, error) {
	if req.Method == "List" && req.Filepath == "/slow" {
		select {
		case f.started <- struct{}{}:
		default:
		}
		select {
		case <-f.release:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	return f.FileLister.Filelist(req)
}

func TestFileManagerSlowDirectoryUsesLatestSelection(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	files := sftp.InMemHandler()
	files.FileList = gatedDirectoryListing{files.FileList, started, release}
	server := sshtest.StartWithSFTP(t, "navigation-test", files)
	t.Cleanup(unblock)
	client, err := sftptransport.Dial(t.Context(), server.Host, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/slow", "/skipped", "/destination"} {
		if err := client.Mkdir(path); err != nil {
			client.Close()
			t.Fatal(err)
		}
	}
	client.Close()
	changes := make(chan struct{}, 1)
	pane := filemanager.New(filemanager.Options{
		Directory: "/", Graphical: true, PreviewDisabled: true,
		Connect: func(ctx context.Context) (*filemanager.FS, error) {
			client, err := sftptransport.Dial(ctx, server.Host, "", false)
			if err != nil {
				return nil, err
			}
			return filemanager.Remote(client), nil
		},
		OnChange: func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		},
	})
	t.Cleanup(func() { unblock(); _ = pane.Close() })
	timeout, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for pane.Snapshot().Path != "/" {
		select {
		case <-changes:
		case <-timeout.Done():
			t.Fatal("root directory did not load")
		}
	}
	pane.Act(filemanager.OpenEntry, "/slow")
	select {
	case <-started:
	case <-timeout.Done():
		t.Fatal("slow directory was not requested")
	}
	for !pane.Snapshot().Navigating {
		select {
		case <-changes:
		case <-timeout.Done():
			t.Fatal("the loading state was not published")
		}
	}
	if state := pane.Snapshot(); state.Path != "/" || len(state.Entries) != 3 {
		t.Fatalf("loading replaced the current listing: %+v", state)
	}
	pane.Act(filemanager.OpenEntry, "/skipped")
	pane.Act(filemanager.OpenEntry, "/destination")
	unblock()
	for {
		state := pane.Snapshot()
		if state.Path == "/destination" && !state.Busy {
			return
		}
		if state.Path != "/" {
			t.Fatalf("a superseded directory replaced the listing: %s", state.Path)
		}
		select {
		case <-changes:
		case <-timeout.Done():
			t.Fatal("latest directory was not opened")
		}
	}
}
