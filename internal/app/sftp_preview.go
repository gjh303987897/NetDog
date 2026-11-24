package app

import (
	"context"
	"errors"
	"path"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
)

func (a *App) sftpFileConnector(route transferRoute) func(context.Context) (*filemanager.FS, error) {
	return func(ctx context.Context) (*filemanager.FS, error) {
		client, err := route.dial(ctx, a.approveHostKey)
		if err != nil {
			return nil, err
		}
		return filemanager.Remote(client), nil
	}
}

func (a *App) stopSFTPPreviewLoad() {
	if a.sftpPreviewCancel != nil {
		a.sftpPreviewCancel()
		a.sftpPreviewCancel = nil
	}
}

func (a *App) clearSFTPPreview() {
	a.stopSFTPPreviewLoad()
	a.sftpPreview = nil
	a.sftpPreviewPanel.resetPreview()
}

func (a *App) loadSFTPFilePreview(logHead bool) {
	name, route := a.sftpSelected, a.sftpTransferRoute
	progress := filemanager.NewPreviewProgress(a.refresh)
	a.startSFTPPreview(name, progress, func(ctx context.Context) (*filemanager.Preview, error) {
		return filemanager.LoadRemotePreview(ctx, a.sftpFileConnector(route), name, true, domain.FileSortName, logHead, progress)
	})
}

func (a *App) showSFTPPDFPage(source *filemanager.Preview, page int) {
	if source == a.sftpPreview {
		a.startSFTPPreview(source.Path, nil, func(ctx context.Context) (*filemanager.Preview, error) {
			return filemanager.RenderPDFPreview(ctx, source, page)
		})
	}
}

func (a *App) startSFTPPreview(name string, progress *filemanager.PreviewProgress, load func(context.Context) (*filemanager.Preview, error)) {
	if a.sftpClient == nil || name == "" {
		return
	}
	a.stopSFTPPreviewLoad()
	ctx, cancel := context.WithCancel(context.Background())
	loading := &filemanager.Preview{Kind: filemanager.PreviewLoading, Path: name, Name: path.Base(name), Progress: progress}
	a.sftpPreview, a.sftpPreviewCancel = loading, cancel
	go func() {
		defer cancel()
		preview, err := load(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			message := "Could not load this preview. Try again or download the file."
			if errors.Is(err, context.DeadlineExceeded) {
				message = "Preview timed out. Try again or download the file."
			}
			preview = &filemanager.Preview{Kind: filemanager.PreviewUnavailable, Path: name, Name: loading.Name, Message: message}
		}
		a.update(func() {
			if a.sftpPreview == loading {
				a.sftpPreview, a.sftpPreviewCancel = preview, nil
			}
		})
	}()
}

func (a *App) cancelSFTPPreview() {
	current := a.sftpPreview
	if current == nil || a.sftpPreviewCancel == nil {
		return
	}
	a.stopSFTPPreviewLoad()
	a.sftpPreview = &filemanager.Preview{
		Kind: filemanager.PreviewUnavailable, Path: current.Path, Name: current.Name, Message: "Preview canceled.",
	}
}

func (a *App) sftpPreviewView(c *ui.Context) {
	surface := ui.Column(c.Key("sftp-file-preview")).Grow(1).FillHeight()
	if a.sftpSelected == "" {
		surface.Padding(14).Gap(6).Children(func() {
			ui.Text(c, a.T("No file selected")).Bold()
			ui.Text(c, a.T("Choose a file to preview it here.")).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		return
	}
	logHead := a.sftpPreview != nil && a.sftpPreview.Kind == filemanager.PreviewLog && !a.sftpPreview.Tail
	a.filePreviewView(c, surface, &a.sftpPreviewPanel, a.sftpPreview, filePreviewActions{
		refresh:    func() { a.loadSFTPFilePreview(logHead) },
		cancel:     a.cancelSFTPPreview,
		download:   func() { a.downloadSFTP(a.sftpSelected, false) },
		showPage:   a.showSFTPPDFPage,
		setLogTail: func(tail bool) { a.loadSFTPFilePreview(!tail) },
	})
}
