package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"netcatty/internal/domain"
	sftptransport "netcatty/internal/transport/sftp"
)

const (
	maxTransfers  = 200
	transferChunk = 64 << 10
)

var errTransferSkipped = errors.New("transfer already complete")

// QueueUpload queues files, expanding directories recursively.
func (a *App) QueueUpload(localPaths []string, remoteDir string) {
	for _, local := range localPaths {
		info, err := os.Stat(local)
		if err != nil {
			a.queueTransfer(domain.TransferDirection(domain.TransferUpload), local, "", 0, err)
			continue
		}
		if !info.IsDir() {
			a.enqueueTransfer(domain.TransferUpload, local, path.Join(remoteDir, filepath.Base(local)), info.Size())
			continue
		}
		root := local
		_ = filepath.WalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			relative, err := filepath.Rel(root, current)
			if err != nil {
				return nil
			}
			fileInfo, err := entry.Info()
			if err != nil {
				return nil
			}
			remote := path.Join(remoteDir, filepath.Base(root), filepath.ToSlash(relative))
			a.enqueueTransfer(domain.TransferUpload, current, remote, fileInfo.Size())
			return nil
		})
	}
}

// QueueDownload queues one remote file.
func (a *App) QueueDownload(remotePath, localPath string) {
	a.enqueueTransfer(domain.TransferDownload, localPath, remotePath, 0)
}

// QueueDownloadDir scans a remote directory and queues every file in it.
func (a *App) QueueDownloadDir(client *sftptransport.Client, remoteDir, localDir string) {
	go func() {
		root := path.Base(remoteDir)
		err := client.Walk(remoteDir, func(entry sftptransport.Entry) error {
			relative := strings.TrimPrefix(strings.TrimPrefix(entry.Path, remoteDir), "/")
			target := filepath.Join(localDir, root, filepath.FromSlash(relative))
			if entry.Dir {
				_ = os.MkdirAll(target, 0o755)
				return nil
			}
			a.enqueueTransfer(domain.TransferDownload, target, entry.Path, entry.Size)
			return nil
		})
		if err != nil {
			a.setSFTPError(err)
		}
		a.refresh()
	}()
}

func (a *App) enqueueTransfer(direction domain.TransferDirection, localPath, remotePath string, total int64) {
	transfer := domain.Transfer{
		ID:         fmt.Sprintf("transfer-%d", a.nextTransfer.Add(1)),
		Direction:  direction,
		LocalPath:  localPath,
		RemotePath: remotePath,
		Status:     domain.TransferQueued,
		Total:      total,
	}
	a.transferMu.Lock()
	a.transfers = append(a.transfers, transfer)
	if len(a.transfers) > maxTransfers {
		a.transfers = a.transfers[len(a.transfers)-maxTransfers:]
	}
	wake := a.transferWake
	a.transferMu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
	a.refresh()
}

func (a *App) queueTransfer(direction domain.TransferDirection, localPath, remotePath string, total int64, err error) {
	a.enqueueTransfer(direction, localPath, remotePath, total)
	if err == nil {
		return
	}
	a.transferMu.Lock()
	if len(a.transfers) > 0 {
		last := &a.transfers[len(a.transfers)-1]
		last.Status = domain.TransferFailed
		last.Error = err.Error()
	}
	a.transferMu.Unlock()
}

// CancelTransfer stops a queued or running transfer.
func (a *App) CancelTransfer(id string) {
	a.transferMu.Lock()
	for i := range a.transfers {
		if a.transfers[i].ID == id && a.transfers[i].Active() {
			a.transfers[i].Status = domain.TransferCanceled
		}
	}
	a.transferMu.Unlock()
	a.refresh()
}

// RetryTransfer queues a failed or canceled transfer again.
func (a *App) RetryTransfer(id string) {
	a.transferMu.Lock()
	for i := range a.transfers {
		if a.transfers[i].ID == id && a.transfers[i].Retryable() {
			a.transfers[i].Status = domain.TransferQueued
			a.transfers[i].Error = ""
			a.transfers[i].Done = 0
		}
	}
	wake := a.transferWake
	a.transferMu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
	a.refresh()
}

// ClearFinishedTransfers removes completed entries from the queue.
func (a *App) ClearFinishedTransfers() {
	a.transferMu.Lock()
	kept := a.transfers[:0]
	for _, transfer := range a.transfers {
		if transfer.Active() {
			kept = append(kept, transfer)
		}
	}
	a.transfers = kept
	a.transferMu.Unlock()
	a.refresh()
}

// Transfers returns a snapshot of the queue.
func (a *App) Transfers() []domain.Transfer {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	return append([]domain.Transfer(nil), a.transfers...)
}

func (a *App) startTransferWorker(client *sftptransport.Client) {
	a.transferMu.Lock()
	stop := a.transferStop
	wake := a.transferWake
	a.transferMu.Unlock()
	go func() {
		for {
			select {
			case <-stop:
				a.cancelQueuedTransfers()
				return
			case <-wake:
			}
			for {
				transfer, ok := a.claimTransfer()
				if !ok {
					break
				}
				a.runTransfer(client, transfer)
			}
		}
	}()
}

func (a *App) cancelQueuedTransfers() {
	a.transferMu.Lock()
	for i := range a.transfers {
		if a.transfers[i].Status == domain.TransferQueued {
			a.transfers[i].Status = domain.TransferCanceled
		}
	}
	a.transferMu.Unlock()
}

func (a *App) claimTransfer() (domain.Transfer, bool) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		if a.transfers[i].Status == domain.TransferQueued {
			a.transfers[i].Status = domain.TransferRunning
			a.transfers[i].Error = ""
			return a.transfers[i], true
		}
	}
	return domain.Transfer{}, false
}

func (a *App) transferCanceled(id string) bool {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		if a.transfers[i].ID == id {
			return a.transfers[i].Status == domain.TransferCanceled
		}
	}
	return true
}

func (a *App) updateTransfer(id string, done int64, total int64) {
	a.transferMu.Lock()
	for i := range a.transfers {
		if a.transfers[i].ID != id {
			continue
		}
		a.transfers[i].Done = done
		if total > 0 {
			a.transfers[i].Total = total
		}
		break
	}
	a.transferMu.Unlock()
}

func (a *App) finishTransfer(id string, status domain.TransferStatus, err error) {
	a.transferMu.Lock()
	for i := range a.transfers {
		if a.transfers[i].ID != id {
			continue
		}
		a.transfers[i].Status = status
		if err != nil {
			a.transfers[i].Error = err.Error()
		} else if status == domain.TransferDone {
			a.transfers[i].Done = a.transfers[i].Total
		}
		break
	}
	a.transferMu.Unlock()
	a.refresh()
}

func (a *App) runTransfer(client *sftptransport.Client, transfer domain.Transfer) {
	var err error
	switch transfer.Direction {
	case domain.TransferUpload:
		err = a.runUpload(client, transfer)
	case domain.TransferDownload:
		err = a.runDownload(client, transfer)
	default:
		err = fmt.Errorf("unknown transfer direction")
	}
	if a.transferCanceled(transfer.ID) {
		a.finishTransfer(transfer.ID, domain.TransferCanceled, nil)
		return
	}
	if err != nil {
		if errors.Is(err, errTransferSkipped) {
			a.finishTransfer(transfer.ID, domain.TransferSkipped, nil)
			return
		}
		a.finishTransfer(transfer.ID, domain.TransferFailed, err)
		return
	}
	a.finishTransfer(transfer.ID, domain.TransferDone, nil)
}

func (a *App) runUpload(client *sftptransport.Client, transfer domain.Transfer) error {
	local, err := os.Open(transfer.LocalPath)
	if err != nil {
		return err
	}
	defer local.Close()
	info, err := local.Stat()
	if err != nil {
		return err
	}
	total := info.Size()
	var offset int64
	if client.Exists(transfer.RemotePath) {
		remoteSize, err := client.StatSize(transfer.RemotePath)
		if err != nil {
			return err
		}
		if remoteSize == total {
			return errTransferSkipped
		}
		if remoteSize < total {
			offset = remoteSize
		}
	}
	if offset > 0 {
		if _, err := local.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}
	if err := client.MkdirAll(path.Dir(transfer.RemotePath)); err != nil {
		return err
	}
	remote, err := client.OpenUpload(transfer.RemotePath, offset)
	if err != nil {
		return err
	}
	defer remote.Close()
	return a.copyTransfer(transfer.ID, remote, local, total, offset)
}

func (a *App) runDownload(client *sftptransport.Client, transfer domain.Transfer) error {
	remoteSize, err := client.StatSize(transfer.RemotePath)
	if err != nil {
		return err
	}
	var offset int64
	if info, err := os.Stat(transfer.LocalPath); err == nil {
		if info.Size() == remoteSize {
			return errTransferSkipped
		}
		if info.Size() < remoteSize {
			offset = info.Size()
		}
	}
	if err := os.MkdirAll(filepath.Dir(transfer.LocalPath), 0o755); err != nil {
		return err
	}
	local, err := os.OpenFile(transfer.LocalPath, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer local.Close()
	if err := local.Truncate(offset); err != nil {
		return err
	}
	if _, err := local.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	remote, err := client.OpenDownload(transfer.RemotePath, offset)
	if err != nil {
		return err
	}
	defer remote.Close()
	return a.copyTransfer(transfer.ID, local, remote, remoteSize, offset)
}

func (a *App) copyTransfer(id string, dst io.Writer, src io.Reader, total, done int64) error {
	buffer := make([]byte, transferChunk)
	lastUpdate := time.Time{}
	for {
		if a.transferCanceled(id) {
			return nil
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			if _, err := dst.Write(buffer[:n]); err != nil {
				return err
			}
			done += int64(n)
			if time.Since(lastUpdate) > 80*time.Millisecond {
				a.updateTransfer(id, done, total)
				a.refresh()
				lastUpdate = time.Now()
			}
		}
		if errors.Is(readErr, io.EOF) {
			a.updateTransfer(id, done, total)
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
