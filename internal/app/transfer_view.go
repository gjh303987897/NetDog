package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func (a *App) fileManagerTransfersButton(c *ui.Context, pane *fileManagerPane, height float32) {
	if pane.transferRoute == "" {
		return
	}
	label := "Transfers"
	if pane.transfersOpen {
		label = "Back to files"
	}
	if ui.Button(c, a.T(label)).PaddingX(fileManagerToolbarPadding).Shrink(0).Height(height).Clicked() {
		pane.transfersOpen = !pane.transfersOpen
		if pane.transfersOpen && pane.previewOpen {
			pane.setPreviewOpen(false)
		}
	}
}

func (a *App) transferSaveError() string {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	return a.transferQueue.err
}

func (a *App) transferList(c *ui.Context, route string, height float32, paneID string) {
	surface := ui.Column(c.Key("sftp-transfers")).FillWidth().MinHeight(0).Gap(5)
	if height == 0 {
		surface.Grow(1)
	} else {
		surface.Height(height)
	}
	surface.Children(func() {
		ui.Row(c).Padding(5, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Transfers")).Bold()
			ui.Spacer(c)
			if ui.Button(c, a.T("Clear finished")).Label(a.T("Clear finished transfers")).Clicked() {
				a.clearFinishedTransfers(route)
			}
		})
		list := ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).PaddingX(10).Label(a.T("Transfers"))
		if paneID != "" {
			a.toolPaneFocus(list.Focusable(), paneID)
		}
		list.Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				empty := true
				items := a.Transfers()
				for i := len(items) - 1; i >= 0; i-- {
					task := items[i]
					if route != "" && task.Route != route && task.Route != "" {
						continue
					}
					empty = false
					a.transferRow(c, task)
				}
				if empty {
					ui.Text(c, a.T("No transfer tasks.")).TextColor(c.Theme().TextMuted)
				}
			})
		})
	})
}

func (a *App) transferRow(c *ui.Context, task domain.Transfer) {
	row := ui.Column(c.Key(task.ID)).FillWidth().Gap(3).PaddingY(2)
	lastStatus := ui.Local(row, "transfer-status", func() domain.TransferStatus { return task.Status })
	completed := ui.Local(row, "transfer-completed", func() bool { return false })
	if *lastStatus != task.Status {
		*completed = task.Status == domain.TransferDone
		*lastStatus = task.Status
	}
	row.Children(func() {
		ui.Text(c, task.Label()).Tooltip(task.RemotePath).Bold().SingleLine().MinWidth(0)
		if task.Total > 0 {
			workspaceProgress(c, task.Label(), task.Fraction(), 130*time.Millisecond, task.Status == domain.TransferRunning)
		}
		ui.Row(c.Key("transfer-status")).Gap(5).AlignItems(ui.Center).Children(func() {
			if task.Status == domain.TransferDone {
				check := ui.Icon(c, iconCheck).Size(12, 12).Shrink(0).TextColor(c.Theme().Success).AccessHidden(true)
				if *completed {
					introPose(c, check, ui.Pose{Scale: 0.75, Fade: 0.45}, 180*time.Millisecond)
				}
			}
			ui.Text(c, fmt.Sprintf("%s · %s", a.T(string(task.Direction)), a.T(string(task.Status)))).FontSize(11).
				TextColor(transferColor(c, task.Status))
		})
		if task.Error != "" {
			ui.Text(c, a.T(task.Error)).FontSize(11).Selectable()
		}
		ui.Row(c).Gap(4).FillWidth().Children(func() {
			switch task.Status {
			case domain.TransferRunning, domain.TransferQueued:
				if ui.Button(c, a.T("Pause")).Clicked() {
					a.PauseTransfer(task.ID)
				}
			case domain.TransferPaused, domain.TransferWaiting:
				if ui.Button(c, a.T("Resume")).Clicked() {
					a.RetryTransfer(task.ID)
				}
			case domain.TransferFailed, domain.TransferCanceled:
				if ui.Button(c, a.T("Retry")).Clicked() {
					a.RetryTransfer(task.ID)
				}
				if ui.Button(c, a.T("Discard transfer")).Clicked() {
					a.discardTransfer(task)
				}
			case domain.TransferConflict:
				if !task.Alternate && ui.Button(c, a.T("Keep both")).Clicked() {
					a.keepBothTransfer(task.ID)
				}
			case domain.TransferReady:
				if ui.Button(c, a.T("Save to device")).Clicked() {
					a.saveTransferToDevice(task)
				}
			}
			if task.Active() || task.Status == domain.TransferPaused || task.Status == domain.TransferConflict || task.Status == domain.TransferReady {
				if ui.Button(c, a.T("Cancel")).Label(a.T("Cancel %s", task.Label())).Clicked() {
					a.CancelTransfer(task.ID)
				}
			}
		})
	})
}
