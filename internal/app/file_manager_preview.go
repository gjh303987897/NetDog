package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/filemanager"
)

func (a *App) fileManagerPreviewView(c *ui.Context, pane *fileManagerPane) {
	preview := pane.session.CurrentPreview()
	if preview != pane.preview {
		pane.preview, pane.previewBitmap = preview, nil
		if preview != nil && preview.Kind == filemanager.PreviewImage && preview.Image != nil {
			pane.previewBitmap = ui.NewBitmap(preview.Image)
		}
	}
	ui.Column(c.Key("file-manager-preview")).Fill().MinWidth(0).MinHeight(0).Clip().
		Label(a.T("File preview")).Role(ui.RoleGroup).Background(c.Theme().Surface).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(4).Children(func() {
			ui.Text(c, a.T("Preview")).FontSize(11).TextColor(c.Theme().TextMuted)
			if preview != nil {
				ui.Text(c, preview.Name).FontSize(14).Bold().SingleLine().Tooltip(preview.Path)
				if preview.Kind == filemanager.PreviewImage {
					ui.Text(c, a.T("%s image · %d × %d pixels", strings.ToUpper(preview.Format), preview.Width, preview.Height)).
						FontSize(11).TextColor(c.Theme().TextMuted)
				}
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		switch {
		case preview == nil:
			ui.Box(c).Grow(1).FillWidth().Padding(16).Center().Children(func() {
				ui.Text(c, a.T("Select a file to preview it here.")).TextColor(c.Theme().TextMuted)
			})
		case preview.Kind == filemanager.PreviewLoading:
			ui.Column(c).Grow(1).FillWidth().Padding(16).Center().Gap(12).Children(func() {
				ui.Spinner(c).Label(a.T("Loading preview…"))
				ui.Text(c, a.T("Loading preview…")).FontSize(12).TextColor(c.Theme().TextMuted)
			})
		case preview.Kind == filemanager.PreviewImage && pane.previewBitmap != nil:
			ui.Box(c).Grow(1).FillWidth().MinHeight(0).Padding(12).Children(func() {
				ui.Image(c, pane.previewBitmap).Fill().MinWidth(0).MinHeight(0).Fit(ui.Contain).
					Label(a.T("Image preview of %s", preview.Name))
			})
		case preview.Kind == filemanager.PreviewUnavailable:
			ui.Box(c).Grow(1).FillWidth().Padding(16).Center().Children(func() {
				ui.Text(c, a.T(preview.Message)).FontSize(12).TextColor(c.Theme().TextMuted)
			})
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
			if preview.Truncated {
				message := "Only the first 256 KiB are shown."
				if preview.Kind == filemanager.PreviewDirectory {
					message = "Only the first 200 directory entries are shown."
				}
				ui.Text(c, a.T(message)).FillWidth().Padding(10).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		}
	})
}
