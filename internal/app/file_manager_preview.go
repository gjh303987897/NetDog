package app

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netdog/internal/applepreview"
	"netdog/internal/filemanager"
)

type filePreviewPanel struct {
	preview       *filemanager.Preview
	previewBitmap *ui.Bitmap
	previewPDF    applepreview.DocumentView
	markdown      markdown.Options
	previewUI     filePreviewState
	imageViewport ui.Handle
	imageState    filePreviewImageState
	pdfWheel      filePreviewPDFWheel
}

type filePreviewActions struct {
	refresh, cancel, download func()
	showPage                  func(*filemanager.Preview, int)
	setLogTail                func(bool)
}

func (a *App) fileManagerPreviewView(c *ui.Context, pane *fileManagerPane, cancel func()) {
	// The file-manager body owns the viewport. Intrinsic table column widths
	// scroll inside it instead of widening the terminal workspace.
	surface := ui.Column(c.Key("file-manager-preview")).Absolute().Left(0).Right(0).Top(0).Bottom(0)
	a.filePreviewView(c, surface, &pane.filePreviewPanel, pane.session.CurrentPreview(), filePreviewActions{
		refresh:    pane.session.Refresh,
		cancel:     cancel,
		showPage:   pane.session.ShowPDFPage,
		setLogTail: pane.session.SetLogPreviewTail,
	})
}

func (a *App) filePreviewView(c *ui.Context, surface ui.Element, pane *filePreviewPanel, preview *filemanager.Preview, actions filePreviewActions) {
	if preview != pane.preview {
		pane.closePreviewPDF()
		pane.preview, pane.previewBitmap = preview, nil
		pane.imageState = filePreviewImageState{zoom: 1}
		pane.pdfWheel = filePreviewPDFWheel{}
		pane.markdown.WrapCode = true
		pane.previewUI.load(preview)
		if preview != nil && preview.Image != nil {
			pane.previewBitmap = ui.NewBitmap(preview.Image)
		}
		if preview != nil && preview.Kind == filemanager.PreviewPDF && preview.PDFPageCount == 0 && preview.Message == "" {
			if view, err := applepreview.NewDocumentView(); err == nil {
				err = view.Load(preview.PDF, a.T("Rendering PDF…"), a.T("This PDF could not be opened."),
					a.T("This PDF is locked. Download it to open it with a password."))
				if err == nil {
					pane.previewPDF = view
				} else {
					_ = view.Close()
				}
			}
			if pane.previewPDF == nil {
				actions.showPage(preview, 0)
			}
		}
	}
	surface.MinWidth(0).MinHeight(0).Clip().Label(a.T("File preview")).Role(ui.RoleGroup).Background(c.Theme().Surface).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(4).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.T("Preview")).Grow(1).FontSize(11).TextColor(c.Theme().TextMuted)
				if ui.Button(c, "↻").Label(a.T("Refresh preview")).Tooltip(a.T("Refresh preview")).Clicked() {
					actions.refresh()
				}
				if actions.download != nil && ui.Button(c, a.T("Download")).Clicked() {
					actions.download()
				}
			})
			if preview != nil {
				ui.Text(c, preview.Name).FontSize(14).Bold().SingleLine().Tooltip(preview.Path)
				if preview.Kind == filemanager.PreviewImage {
					ui.Text(c, a.T("%s image · %d × %d pixels", strings.ToUpper(preview.Format), preview.Width, preview.Height)).
						FontSize(11).TextColor(c.Theme().TextMuted)
					if pane.previewBitmap != nil {
						a.filePreviewImageControls(c, pane)
					}
				}
				if preview.Kind == filemanager.PreviewArchive {
					ui.Text(c, a.T("%s archive · %d entries shown", strings.ToUpper(preview.Format), len(preview.Archive))).
						FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if preview.Kind == filemanager.PreviewPDF && preview.PDFPageCount > 0 {
					a.filePreviewPDFControls(c, preview, actions.showPage)
				}
				if preview.Kind != filemanager.PreviewLoading {
					a.filePreviewControls(c, &pane.previewUI, preview, actions.setLogTail)
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		if preview != nil && preview.Warning != "" {
			ui.Text(c, a.T(preview.Warning)).FillWidth().Padding(10).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		type previewIdentity struct {
			path  string
			ready bool
		}
		identity := previewIdentity{}
		if preview != nil {
			identity.path = preview.Path
			identity.ready = preview.Kind != filemanager.PreviewLoading && preview.Kind != filemanager.PreviewUnavailable &&
				(preview.Kind != filemanager.PreviewPDF || pane.previewBitmap != nil || pane.previewPDF != nil)
		}
		body := ui.Column(c.Key("preview-content")).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Clip()
		contentMotion(c, body, identity, identity.ready && pane.previewPDF == nil, ui.Pose{Fade: 0.28})
		body.Children(func() {
			switch {
			case preview == nil:
				ui.Box(c).Grow(1).FillWidth().Padding(16).Center().Children(func() {
					ui.Text(c, a.T("Select a file to preview it here.")).TextColor(c.Theme().TextMuted)
				})
			case preview.Kind == filemanager.PreviewLoading || (preview.Kind == filemanager.PreviewPDF && pane.previewPDF == nil && pane.previewBitmap == nil && preview.Message == ""):
				ui.Column(c).Grow(1).FillWidth().Padding(16).Center().Gap(12).Children(func() {
					a.filePreviewLoading(c, preview)
					if actions.cancel != nil && ui.Button(c, a.T("Cancel")).MinHeight(44).Clicked() {
						actions.cancel()
					}
				})
			case preview.Kind == filemanager.PreviewImage && pane.previewBitmap != nil:
				a.filePreviewImageView(c, pane, preview)
			case preview.Kind == filemanager.PreviewPDF && pane.previewBitmap != nil:
				ui.Box(c.Key("file-preview-pdf-page")).Grow(1).FillWidth().MinHeight(0).Padding(12).
					HandleInput(func(event ui.InputEvent) bool {
						return a.handleFilePreviewPDFScroll(pane, preview, actions.showPage, event)
					}).Children(func() {
					ui.Image(c, pane.previewBitmap).Fill().MinWidth(0).MinHeight(0).Fit(ui.Contain).
						Label(a.T("Page %d of %d", preview.PDFPage+1, preview.PDFPageCount))
				})
			case preview.Kind == filemanager.PreviewPDF && pane.previewPDF != nil:
				ui.NativeView(c, pane.previewPDF).Grow(1).FillWidth().MinHeight(0).MinWidth(0)
			case preview.Kind == filemanager.PreviewUnavailable || preview.Kind == filemanager.PreviewPDF:
				ui.Box(c).Grow(1).FillWidth().Padding(16).Center().Children(func() {
					ui.Text(c, a.T(preview.Message)).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			case preview.Kind == filemanager.PreviewJSON || preview.Kind == filemanager.PreviewJSONLines:
				a.filePreviewJSON(c, preview, &pane.previewUI)
			case preview.Kind == filemanager.PreviewTable:
				a.filePreviewTable(c, preview, &pane.previewUI)
			case preview.Kind == filemanager.PreviewArchive:
				a.filePreviewArchive(c, preview, &pane.previewUI)
			case preview.Kind == filemanager.PreviewLog ||
				(preview.Kind == filemanager.PreviewText && pane.previewUI.code != nil && pane.previewUI.code.Buffer.Language() != nil):
				a.filePreviewEditor(c, preview, &pane.previewUI, false)
			default:
				ui.Scroll(c.Key("file-preview-scroll-" + preview.Path)).Grow(1).FillWidth().MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Padding(16).Children(func() {
						if preview.Kind == filemanager.PreviewMarkdown {
							markdown.View(c, preview.Text, &pane.markdown).FillWidth()
						} else if preview.Text == "" {
							ui.Text(c, a.T("Nothing to preview.")).TextColor(c.Theme().TextMuted)
						} else {
							ui.Text(c, preview.Text).FillWidth().FontSize(13).Selectable()
						}
					})
				})
			}
		})
		if preview != nil && preview.Truncated {
			message := "Only the first 256 KiB are shown."
			switch preview.Kind {
			case filemanager.PreviewDirectory:
				message = "Only the first 200 directory entries are shown."
			case filemanager.PreviewLog:
				if preview.Tail {
					message = "Showing the end of the log (up to 256 KiB)."
				} else if preview.Format == "gzip" {
					message = "Showing the beginning of the compressed log (up to 256 KiB)."
				}
			case filemanager.PreviewJSONLines, filemanager.PreviewTable:
				message = "Preview is limited to 200 records and 256 KiB."
			case filemanager.PreviewArchive:
				message = "Archive preview is limited to 500 entries and bounded directory reads."
			}
			ui.Text(c, a.T(message)).FillWidth().Padding(10).FontSize(11).TextColor(c.Theme().TextMuted)
		}
	})
}

func (a *App) filePreviewLoading(c *ui.Context, preview *filemanager.Preview) {
	progress := preview.Progress.Snapshot()
	if progress.Total > 0 {
		label := a.T("Reading remote PDF…")
		fraction := float64(progress.Read) / float64(progress.Total)
		ui.Column(c).FillWidth().MaxWidth(320).Gap(8).Children(func() {
			ui.Text(c, label).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(c.Theme().TextMuted)
			workspaceProgress(c, label, fraction, 130*time.Millisecond, progress.Read < progress.Total)
			ui.Text(c, a.T("%s / %s · %d%%", formatBytes(progress.Read), formatBytes(progress.Total), progress.Read*100/progress.Total)).
				FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		return
	}
	label := a.T("Loading preview…")
	if progress.Rendering || preview.Kind == filemanager.PreviewPDF {
		label = a.T("Rendering PDF…")
	}
	ui.Spinner(c).Label(label)
	ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted)
}

func (pane *filePreviewPanel) closePreviewPDF() {
	if pane.previewPDF != nil {
		_ = pane.previewPDF.Close()
		pane.previewPDF = nil
	}
}

func (pane *filePreviewPanel) resetPreview() {
	pane.closePreviewPDF()
	*pane = filePreviewPanel{imageViewport: pane.imageViewport}
}

type filePreviewPDFWheel struct {
	delta     float32
	last      time.Time
	requested bool
}

func (a *App) handleFilePreviewPDFScroll(pane *filePreviewPanel, preview *filemanager.Preview, showPage func(*filemanager.Preview, int), event ui.InputEvent) bool {
	if event.Kind != ui.InputScroll || event.DY == 0 || math.Abs(float64(event.DX)) > math.Abs(float64(event.DY)) {
		return false
	}
	if event.Momentum {
		return true
	}
	unlock := a.lockStateIfNeeded()
	defer unlock()
	wheel := &pane.pdfWheel
	if pane.preview != preview || wheel.requested {
		return true
	}
	if event.Precise {
		// Touchpads send several small deltas for a single turn.
		if event.Time.Sub(wheel.last) > 250*time.Millisecond || (wheel.delta < 0) != (event.DY < 0) {
			wheel.delta = 0
		}
		wheel.last = event.Time
		wheel.delta += event.DY
		if math.Abs(float64(wheel.delta)) < 48 {
			return true
		}
	}
	wheel.delta = 0
	page := preview.PDFPage + 1
	if event.DY < 0 {
		page = preview.PDFPage - 1
	}
	if page >= 0 && page < preview.PDFPageCount {
		wheel.requested = true
		showPage(preview, page)
	}
	return true
}

func (a *App) filePreviewPDFControls(c *ui.Context, preview *filemanager.Preview, showPage func(*filemanager.Preview, int)) {
	ui.Row(c.Key("file-preview-pdf-pages")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		previous, next := a.T("Previous page"), a.T("Next page")
		if ui.Button(c, "‹").Label(previous).Tooltip(previous).Disabled(preview.PDFPage <= 0).Clicked() {
			showPage(preview, preview.PDFPage-1)
		}
		ui.Text(c, a.T("Page %d of %d", preview.PDFPage+1, preview.PDFPageCount)).FontSize(12)
		if ui.Button(c, "›").Label(next).Tooltip(next).Disabled(preview.PDFPage+1 >= preview.PDFPageCount).Clicked() {
			showPage(preview, preview.PDFPage+1)
		}
	})
}
