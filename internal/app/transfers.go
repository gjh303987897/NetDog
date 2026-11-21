package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/store"
	sftptransport "netcatty/internal/transport/sftp"
	sshtransport "netcatty/internal/transport/ssh"
)

const maxTransfers = 2000

type transferRoute struct {
	hostID, identity string
	hops             []domain.Host
	known            string
	verify           bool
	scratch          string
}

func newTransferRoute(hops []domain.Host, known string, verify bool, scratch string) transferRoute {
	if len(hops) == 0 {
		return transferRoute{}
	}
	hash := sha256.New()
	for _, host := range hops {
		fmt.Fprintf(hash, "%q %q %q %d\n", host.ID, host.Username, host.Hostname, host.Port)
	}
	return transferRoute{hostID: hops[len(hops)-1].ID, identity: hex.EncodeToString(hash.Sum(nil)),
		hops: slices.Clone(hops), known: known, verify: verify, scratch: scratch}
}

func (a *App) transferRoute(hops []domain.Host) transferRoute {
	scratch := ""
	if a.store != nil {
		scratch = filepath.Join(filepath.Dir(a.store.Path()), "sftp-spool")
	}
	return newTransferRoute(hops, a.knownHostsPath, a.Settings.VerifyHostKeys, scratch)
}

func (r transferRoute) dial(ctx context.Context, approve sshtransport.HostKeyApprover) (*sftptransport.Client, error) {
	handshake, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return sftptransport.DialRouteWithApproval(handshake, r.hops, r.known, r.verify, approve)
}

type transferQueue struct {
	store     *store.Store
	routes    map[string]transferRoute
	wake      chan struct{}
	ctx       context.Context
	stop      context.CancelFunc
	stopped   bool
	active    string
	interrupt context.CancelFunc
	handling  map[string]bool
	err       string
}

func (a *App) loadTransferTasks(s *store.Store) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	items, err := s.LoadTransfers()
	if err != nil {
		a.transferQueue.err = err.Error()
		return
	}
	a.transferQueue.store = s
	for i := range items {
		if items[i].Status == domain.TransferQueued || items[i].Status == domain.TransferRunning {
			items[i].Status = domain.TransferWaiting
		}
	}
	a.transfers = items
}

// saveTransfersLocked is called on task transitions. The staged file itself is
// the durable record of bytes copied, so progress updates need no disk writes.
func (a *App) saveTransfersLocked() error {
	if a.transferQueue.store == nil {
		return nil
	}
	if err := a.transferQueue.store.SaveTransfers(a.transfers); err != nil {
		a.transferQueue.err = err.Error()
		return err
	}
	a.transferQueue.err = ""
	return nil
}

func (a *App) activateTransfers(route transferRoute) {
	if route.identity == "" {
		return
	}
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	q := &a.transferQueue
	if q.stopped {
		return
	}
	if q.routes == nil {
		q.routes = make(map[string]transferRoute)
	}
	q.routes[route.identity] = route
	changed := false
	for i := range a.transfers {
		t := &a.transfers[i]
		if t.Route == route.identity && t.Status == domain.TransferWaiting {
			t.Status, t.Error = domain.TransferQueued, ""
			changed = true
		}
	}
	if changed {
		_ = a.saveTransfersLocked()
	}
	a.wakeTransfersLocked()
}

func (a *App) wakeTransfersLocked() {
	q := &a.transferQueue
	if q.wake == nil && q.routes != nil && len(a.transfers) != 0 {
		q.wake = make(chan struct{}, 1)
		q.ctx, q.stop = context.WithCancel(context.Background())
		go a.transferWorker(q.ctx, q.wake)
	}
	select {
	case a.transferQueue.wake <- struct{}{}:
	default:
	}
}

func (a *App) stopTransfers() {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	a.transferQueue.stopped = true
	if a.transferQueue.stop != nil {
		a.transferQueue.stop()
	}
	for i := range a.transfers {
		if a.transfers[i].Status == domain.TransferRunning || a.transfers[i].Status == domain.TransferQueued {
			a.transfers[i].Status = domain.TransferWaiting
		}
	}
	_ = a.saveTransfersLocked()
}

func (a *App) QueueUpload(local []string, remote string) {
	_ = a.queueUploads(context.Background(), a.sftpTransferRoute, local, remote, false)
}

func (a *App) queueUploads(ctx context.Context, route transferRoute, local []string, remote string, mobile bool) error {
	var tasks []domain.Transfer
	var owned []string
	keep := false
	defer func() {
		if !keep {
			for _, name := range owned {
				_ = os.RemoveAll(name)
			}
		}
	}()
	for _, file := range local {
		if mobile {
			const private = 0o700
			if route.scratch == "" {
				return errors.New("transfer storage is unavailable")
			}
			if err := os.MkdirAll(route.scratch, private); err != nil {
				return err
			}
			dir, err := os.MkdirTemp(route.scratch, "upload-")
			if err != nil {
				return err
			}
			owned = append(owned, dir)
			name := filepath.Join(dir, filepath.Base(file))
			if err := stagePickedFile(ctx, file, name); err != nil {
				return err
			}
			file = name
		}
		err := filepath.WalkDir(file, func(current string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() || !entry.Type().IsRegular() {
				return nil
			}
			if len(tasks) >= maxTransfers {
				return errors.New("too many transfer tasks")
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(filepath.Dir(file), current)
			if err != nil {
				return err
			}
			tasks = append(tasks, domain.Transfer{Direction: domain.TransferUpload, LocalPath: current,
				RemotePath: path.Join(remote, filepath.ToSlash(relative)), Total: info.Size(), MobileFile: mobile})
			return nil
		})
		if err != nil {
			return err
		}
	}
	if err := a.queueTransferTasks(route, tasks); err != nil {
		return err
	}
	keep = true
	return nil
}

func stagePickedFile(ctx context.Context, source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = copyTransferBytes(ctx, out, in, 0, nil)
	return errors.Join(err, out.Close())
}

func (a *App) queueTransferTasks(route transferRoute, tasks []domain.Transfer) error {
	if len(tasks) == 0 {
		return nil
	}
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	if a.transferQueue.stopped {
		return os.ErrClosed
	}
	if len(a.transfers)+len(tasks) > maxTransfers {
		return errors.New("too many transfer tasks")
	}
	for i := range tasks {
		var token [16]byte
		rand.Read(token[:])
		tasks[i].ID = hex.EncodeToString(token[:])
		tasks[i].Status = domain.TransferQueued
		tasks[i].Route, tasks[i].HostID = route.identity, route.hostID
	}
	previous := len(a.transfers)
	a.transfers = append(a.transfers, tasks...)
	if err := a.saveTransfersLocked(); err != nil {
		a.transfers = a.transfers[:previous]
		return err
	}
	a.wakeTransfersLocked()
	a.refresh()
	return nil
}

func (a *App) changeTransfer(id string, change func(*domain.Transfer) bool) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		task := &a.transfers[i]
		if task.ID != id || !change(task) {
			continue
		}
		if id == a.transferQueue.active && a.transferQueue.interrupt != nil &&
			(task.Status == domain.TransferPaused || task.Status == domain.TransferCanceled) {
			a.transferQueue.interrupt()
		}
		_ = a.saveTransfersLocked()
		a.wakeTransfersLocked()
		a.refresh()
		return
	}
}

func (a *App) transferHasStatusLocked(id string, status domain.TransferStatus) bool {
	for _, transfer := range a.transfers {
		if transfer.ID == id {
			return transfer.Status == status
		}
	}
	return false
}

func (a *App) PauseTransfer(id string) {
	a.changeTransfer(id, func(t *domain.Transfer) bool {
		if !t.Active() {
			return false
		}
		t.Status, t.Error = domain.TransferPaused, ""
		return true
	})
}

func (a *App) CancelTransfer(id string) {
	a.changeTransfer(id, func(t *domain.Transfer) bool {
		if !t.Active() && t.Status != domain.TransferPaused && t.Status != domain.TransferConflict && t.Status != domain.TransferReady {
			return false
		}
		if a.transferQueue.handling[id] {
			return false
		}
		t.Status, t.Error = domain.TransferCanceled, ""
		return true
	})
}

func (a *App) RetryTransfer(id string) {
	a.changeTransfer(id, func(t *domain.Transfer) bool {
		if a.transferQueue.handling[id] {
			return false
		}
		if !t.Retryable() && t.Status != domain.TransferPaused && t.Status != domain.TransferWaiting {
			return false
		}
		t.Status, t.Error = domain.TransferQueued, ""
		if t.Route != "" && a.transferQueue.routes[t.Route].identity == "" {
			t.Status = domain.TransferWaiting
		}
		return true
	})
}

func (a *App) keepBothTransfer(id string) {
	a.changeTransfer(id, func(t *domain.Transfer) bool {
		if t.Status != domain.TransferConflict || t.Alternate {
			return false
		}
		t.Alternate, t.Status, t.Error = true, domain.TransferQueued, ""
		return true
	})
}

func (a *App) ClearFinishedTransfers() {
	a.clearFinishedTransfers("")
}

func (a *App) clearFinishedTransfers(route string) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	a.transfers = slices.DeleteFunc(a.transfers, func(t domain.Transfer) bool {
		if (route != "" && t.Route != route) || t.ID == a.transferQueue.active {
			return false
		}
		return t.Status == domain.TransferDone || t.Status == domain.TransferSkipped
	})
	_ = a.saveTransfersLocked()
	a.refresh()
}

func (a *App) Transfers() []domain.Transfer {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	return slices.Clone(a.transfers)
}

func (a *App) transferWorker(ctx context.Context, wake <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		a.drainTransfers(ctx)
	}
}

func (a *App) drainTransfers(ctx context.Context) {
	var client *sftptransport.Client
	var connectedRoute string
	defer func() {
		if client != nil {
			_ = client.Close()
		}
	}()
	for ctx.Err() == nil {
		task, route, job, cancel, ok := a.claimTransfer(ctx)
		if !ok {
			return
		}
		if client != nil && connectedRoute != route.identity {
			_ = client.Close()
			client = nil
		}
		connectedRoute = route.identity
		result, err := a.runTransferTask(job, task, route, &client)
		cancel()
		a.finishTransfer(task.ID, result, err)
	}
}

func (a *App) claimTransfer(ctx context.Context) (domain.Transfer, transferRoute, context.Context, context.CancelFunc, bool) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		t := &a.transfers[i]
		route, found := a.transferQueue.routes[t.Route]
		if !found || t.Status != domain.TransferQueued {
			continue
		}
		job, cancel := context.WithCancel(ctx)
		t.Status = domain.TransferRunning
		a.transferQueue.active, a.transferQueue.interrupt = t.ID, cancel
		a.refresh()
		return *t, route, job, cancel, true
	}
	return domain.Transfer{}, transferRoute{}, nil, nil, false
}

func (a *App) finishTransfer(id string, result domain.TransferStatus, err error) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	a.transferQueue.active, a.transferQueue.interrupt = "", nil
	for i := range a.transfers {
		t := &a.transfers[i]
		if t.ID != id {
			continue
		}
		if t.Status == domain.TransferRunning || result == domain.TransferDone || result == domain.TransferReady {
			t.Status = result
			if err != nil {
				t.Error = err.Error()
			} else {
				t.Error = ""
			}
		}
		if t.Status == domain.TransferWaiting && err != nil {
			// Tasks queued for this same disconnected route wait together.
			for j := range a.transfers {
				pending := &a.transfers[j]
				if pending.Route == t.Route && pending.Status == domain.TransferQueued {
					pending.Status = domain.TransferWaiting
				}
			}
		}
		_ = a.saveTransfersLocked()
		a.refresh()
		return
	}
}

func (a *App) runTransferTask(ctx context.Context, task domain.Transfer, route transferRoute, connection **sftptransport.Client) (domain.TransferStatus, error) {
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		client := *connection
		if client == nil {
			client, err = route.dial(ctx, a.approveHostKey)
			*connection = client
		}
		if client != nil {
			stop := context.AfterFunc(ctx, func() { _ = client.Close() })
			timer := time.AfterFunc(45*time.Second, func() { _ = client.Close() })
			err = a.copyTask(ctx, task, route, client, func() { timer.Reset(45 * time.Second) })
			running := timer.Stop()
			uncanceled := stop()
			if !running || !uncanceled || transferConnectionError(err) {
				_ = client.Close()
				*connection = nil
			}
		}
		switch {
		case err == nil:
			if task.MobileFile && task.Direction == domain.TransferDownload {
				return domain.TransferReady, nil
			}
			return domain.TransferDone, nil
		case errors.Is(err, errDestinationExists):
			return domain.TransferConflict, nil
		case ctx.Err() != nil:
			return domain.TransferWaiting, ctx.Err()
		case !transferConnectionError(err):
			return domain.TransferFailed, err
		case attempt == 0:
			select {
			case <-ctx.Done():
				return domain.TransferWaiting, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
	}
	return domain.TransferWaiting, err
}

func transferConnectionError(err error) bool {
	var network net.Error
	return errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || sftptransport.ConnectionLost(err)
}
