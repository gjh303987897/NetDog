package proxmox

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type HistoryPoint struct {
	Time      int64    `json:"time"`
	CPU       *float64 `json:"cpu"`
	Memory    *float64 `json:"mem"`
	TotalMem  *float64 `json:"maxmem"`
	NetIn     *float64 `json:"netin"`
	NetOut    *float64 `json:"netout"`
	DiskRead  *float64 `json:"diskread"`
	DiskWrite *float64 `json:"diskwrite"`
	IOWait    *float64 `json:"iowait"`
	DiskUsed  *float64 `json:"disk"`
	DiskTotal *float64 `json:"maxdisk"`
}

func (c *Client) History(ctx context.Context, resource Resource, period string) ([]HistoryPoint, error) {
	if period != "hour" && period != "day" && period != "week" {
		return nil, ErrResponse
	}
	path := "/nodes/" + resource.Node
	if resource.Type != "node" {
		var err error
		path, err = guestPath(resource)
		if err != nil {
			return nil, err
		}
	} else if !validNode(resource.Node) {
		return nil, ErrResponse
	}
	var samples []struct {
		HistoryPoint
		MemoryUsed  *float64 `json:"memused"`
		MemoryTotal *float64 `json:"memtotal"`
		RootUsed    *float64 `json:"rootused"`
		RootTotal   *float64 `json:"roottotal"`
	}
	if _, err := c.get(ctx, path+"/rrddata", url.Values{"timeframe": {period}}, 2<<20, &samples); err != nil {
		return nil, err
	}
	history := make([]HistoryPoint, 0, len(samples))
	for _, sample := range samples {
		if sample.Time <= 0 {
			continue
		}
		if resource.Type == "node" {
			sample.Memory, sample.TotalMem = sample.MemoryUsed, sample.MemoryTotal
			sample.DiskUsed, sample.DiskTotal = sample.RootUsed, sample.RootTotal
		}
		history = append(history, sample.HistoryPoint)
	}
	slices.SortFunc(history, func(a, b HistoryPoint) int { return cmp.Compare(a.Time, b.Time) })
	return history[max(0, len(history)-2048):], nil
}

type Snapshot struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Time        int64  `json:"snaptime"`
}

func (c *Client) Snapshots(ctx context.Context, guest Resource) ([]Snapshot, error) {
	path, err := guestPath(guest)
	if err != nil {
		return nil, err
	}
	var snapshots []Snapshot
	if _, err := c.get(ctx, path+"/snapshot", nil, maxLogBytes, &snapshots); err != nil {
		return nil, err
	}
	snapshots = slices.DeleteFunc(snapshots, func(s Snapshot) bool {
		return s.Name == "" || s.Name == "current"
	})
	slices.SortStableFunc(snapshots, func(a, b Snapshot) int { return cmp.Compare(b.Time, a.Time) })
	return snapshots[:min(100, len(snapshots))], nil
}

type Backup struct {
	Volume  string `json:"volid"`
	Created int64  `json:"ctime"`
	Size    int64  `json:"size"`
	Storage string `json:"-"`
}

var storageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,127}$`)

func (r Resource) CanListBackups() bool {
	return r.Type == "storage" && validNode(r.Node) && storageName.MatchString(r.Storage) &&
		(r.Content == "" || slices.Contains(strings.Split(r.Content, ","), "backup"))
}

func (c *Client) Backups(ctx context.Context, guest Resource, storage Resource) ([]Backup, error) {
	if guest.GuestKey() == "" || !storage.CanListBackups() {
		return nil, ErrResponse
	}
	var backups []Backup
	params := url.Values{"content": {"backup"}, "vmid": {strconv.Itoa(guest.VMID)}}
	if _, err := c.get(ctx, "/nodes/"+storage.Node+"/storage/"+storage.Storage+"/content", params, maxInventoryBytes, &backups); err != nil {
		return nil, err
	}
	backups = slices.DeleteFunc(backups, func(b Backup) bool { return b.Volume == "" })
	for i := range backups {
		backups[i].Storage = storage.Storage
	}
	slices.SortStableFunc(backups, func(a, b Backup) int { return cmp.Compare(b.Created, a.Created) })
	return backups[:min(100, len(backups))], nil
}

type BackupSummary struct {
	Latest  *Backup
	Checked int
	Denied  int
	Partial bool
}

// BackupInventory checks a bounded set of stores, preferring the current
// node. Shared stores use one representative node.
func (c *Client) BackupInventory(ctx context.Context, guest Resource, resources []Resource) BackupSummary {
	const maxStores = 8
	var candidates []Resource
	nodeOffline := make(map[string]bool)
	for _, resource := range resources {
		if resource.Type == "node" {
			nodeOffline[resource.Node] = resource.Status == "offline"
		}
	}
	skipped := false
	for _, resource := range resources {
		if !resource.CanListBackups() {
			continue
		}
		if nodeOffline[resource.Node] {
			skipped = true
			continue
		}
		candidates = append(candidates, resource)
	}
	slices.SortStableFunc(candidates, func(a, b Resource) int {
		if a.Node == guest.Node && b.Node != guest.Node {
			return -1
		}
		if b.Node == guest.Node && a.Node != guest.Node {
			return 1
		}
		return 0
	})
	seen := make(map[string]bool)
	var stores []Resource
	for _, candidate := range candidates {
		key := candidate.Node + "/" + candidate.Storage
		if candidate.Shared {
			key = candidate.Storage
		}
		if !seen[key] {
			stores = append(stores, candidate)
			seen[key] = true
		}
	}
	summary := BackupSummary{Partial: skipped || len(stores) > maxStores}
	stores = stores[:min(maxStores, len(stores))]
	type result struct {
		backups []Backup
		err     error
	}
	results := make([]result, len(stores))
	var workers sync.WaitGroup
	for worker := range min(3, len(stores)) {
		workers.Go(func() {
			for i := worker; i < len(stores); i += 3 {
				query, cancel := context.WithTimeout(ctx, 3*time.Second)
				results[i].backups, results[i].err = c.Backups(query, guest, stores[i])
				cancel()
			}
		})
	}
	workers.Wait()
	for _, result := range results {
		switch {
		case errors.Is(result.err, ErrPermission):
			summary.Denied++
			summary.Partial = true
		case result.err != nil:
			summary.Partial = true
		default:
			summary.Checked++
			if len(result.backups) > 0 && (summary.Latest == nil || result.backups[0].Created > summary.Latest.Created) {
				latest := result.backups[0]
				summary.Latest = &latest
			}
		}
	}
	return summary
}

func (c *Client) LatestBackupFailure(ctx context.Context, guest Resource) (*Task, error) {
	if guest.GuestKey() == "" || !validNode(guest.Node) {
		return nil, ErrResponse
	}
	tasks, err := c.filteredTasks(ctx, guest.Node, guest.VMID, TasksBackup, true)
	if err != nil {
		return nil, err
	}
	var latest *Task
	if len(tasks) > 0 {
		latest = &tasks[0]
	}
	// A cluster task may refer to the previous node after a migration. Group
	// jobs omit the guest ID, so use their log to confirm a guest failure.
	recent, err := c.filteredTasks(ctx, "", 0, TasksBackup, true)
	if err != nil {
		return latest, nil
	}
	id := strconv.Itoa(guest.VMID)
	groupChecks := 0
	for _, task := range recent {
		if latest != nil && task.StartTime <= latest.StartTime {
			break
		}
		if task.GuestID == id {
			return &task, nil
		}
		if task.GuestID != "" || groupChecks >= 3 {
			continue
		}
		groupChecks++
		query, cancel := context.WithTimeout(ctx, time.Second)
		matches := c.backupLogShowsFailure(query, task, id)
		cancel()
		if matches {
			return &task, nil
		}
	}
	return latest, nil
}

func (c *Client) backupLogShowsFailure(ctx context.Context, task Task, id string) bool {
	prefix := "ERROR: Backup of VM " + id + " failed"
	page, err := c.TaskLog(ctx, task, 0)
	for range 3 {
		if err != nil {
			return false
		}
		for _, line := range page.Lines {
			if strings.HasPrefix(line.Text, prefix) {
				return true
			}
		}
		if !page.More {
			break
		}
		next := LogPageSize
		if len(page.Lines) != 0 {
			next = max(next, page.Lines[len(page.Lines)-1].Number)
		}
		// Multi-guest jobs can have thousands of progress lines. Inspect the
		// first pages and the tail without fetching the whole log.
		if next > LogPageSize && page.Total > int64(next+LogPageSize) {
			next = int(page.Total) - LogPageSize
		}
		if next <= 0 || next >= int(page.Total) && page.Total >= 0 {
			break
		}
		page, err = c.TaskLog(ctx, task, next)
	}
	return false
}
