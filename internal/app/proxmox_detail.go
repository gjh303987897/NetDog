package app

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/transport/proxmox"
)

type proxmoxDetail struct {
	canPower       bool
	permissionAt   time.Time
	permissionErr  i18n.Message
	addresses      []string
	addressesSeen  bool
	panel          string
	period         string
	history        []proxmox.HistoryPoint
	historyPeriod  string
	historyRefresh time.Time
	snapshots      []proxmox.Snapshot
	backup         *proxmoxBackupDetails
}

type proxmoxBackupDetails struct {
	inventory proxmox.BackupSummary
	failure   *proxmox.Task
	taskErr   i18n.Message
}

func (a *App) selectProxmoxResource(s *proxmoxSession, resource proxmox.Resource) {
	s.cancelRequest()
	s.selected, s.detail, s.confirmPower = proxmoxResourceKey(resource), proxmoxDetail{}, ""
	s.notice = i18n.Message{}
	a.loadProxmoxPermission(s)
}

func (a *App) loadProxmoxPermission(s *proxmoxSession) {
	resource, _ := s.selectedResource()
	client := s.client
	if client == nil || resource.GuestKey() == "" || resource.Template {
		return
	}
	type permission struct {
		granted bool
		notice  i18n.Message
	}
	runProxmoxRequest(a, s, func(ctx context.Context) (permission, error) {
		granted, err := client.GuestCanPower(ctx, resource)
		if err == nil {
			return permission{granted: granted}, nil
		}
		if proxmoxConnectionLost(err) || errors.Is(err, proxmox.ErrAuthentication) || errors.Is(err, proxmox.ErrTLS) {
			return permission{}, err
		}
		return permission{notice: proxmoxNotice(err)}, nil
	}, func(result permission) {
		s.detail.canPower, s.detail.permissionErr = result.granted, result.notice
		s.detail.permissionAt = time.Now()
	})
}

func (a *App) loadProxmoxAddresses(s *proxmoxSession, guest proxmox.Resource) {
	client := s.client
	runProxmoxRequest(a, s, func(ctx context.Context) ([]string, error) {
		current, err := client.ResolveGuest(ctx, guest)
		if err != nil {
			return nil, err
		}
		return client.GuestAddresses(ctx, current)
	}, func(addresses []string) {
		s.detail.addresses, s.detail.addressesSeen = addresses, true
	})
}

func (a *App) proxmoxAddressMatches(address string) []domain.Host {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return nil
	}
	var hosts []domain.Host
	for _, host := range a.Hosts {
		hostIP, err := netip.ParseAddr(host.Hostname)
		if err == nil && hostIP.Unmap() == ip.Unmap() && domain.NormalizeHost(host).Protocol == domain.ProtocolSSH {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func (a *App) openProxmoxDetail(s *proxmoxSession, resource proxmox.Resource, panel, period string) {
	s.cancelRequest()
	s.detail.panel = panel
	s.confirmPower = ""
	client := s.client
	resolved := func(ctx context.Context) (proxmox.Resource, error) {
		if resource.GuestKey() != "" {
			return client.ResolveGuest(ctx, resource)
		}
		return resource, nil
	}
	switch panel {
	case "history":
		a.loadProxmoxHistory(s, resource, period)
	case "snapshots":
		s.detail.snapshots = nil
		runProxmoxRequest(a, s, func(ctx context.Context) ([]proxmox.Snapshot, error) {
			guest, err := resolved(ctx)
			if err != nil {
				return nil, err
			}
			return client.Snapshots(ctx, guest)
		}, func(snapshots []proxmox.Snapshot) { s.detail.snapshots = snapshots })
	case "backups":
		s.detail.backup = nil
		runProxmoxRequest(a, s, func(ctx context.Context) (*proxmoxBackupDetails, error) {
			resources, err := client.Resources(ctx)
			if err != nil {
				return nil, err
			}
			var guest proxmox.Resource
			for _, item := range resources {
				if item.GuestKey() == resource.GuestKey() {
					guest = item
					break
				}
			}
			if guest.GuestKey() == "" {
				return nil, proxmox.ErrGuestMissing
			}
			// Keep one slow datastore or task history endpoint from hiding the
			// results that the other endpoints did return.
			query, cancel := context.WithTimeout(ctx, 4*time.Second)
			failure, err := client.LatestBackupFailure(query, guest)
			cancel()
			detail := &proxmoxBackupDetails{failure: failure}
			if err != nil {
				detail.taskErr = proxmoxNotice(err)
			}
			detail.inventory = client.BackupInventory(ctx, guest, resources)
			return detail, nil
		}, func(detail *proxmoxBackupDetails) { s.detail.backup = detail })
	}
}

const proxmoxHistoryRefreshInterval = time.Minute

func (a *App) loadProxmoxHistory(s *proxmoxSession, resource proxmox.Resource, period string) {
	client := s.client
	if client == nil {
		return
	}
	s.detail.period = period
	s.detail.historyRefresh = time.Now().Add(proxmoxHistoryRefreshInterval)
	runProxmoxRequest(a, s, func(ctx context.Context) ([]proxmox.HistoryPoint, error) {
		if resource.GuestKey() != "" {
			current, err := client.ResolveGuest(ctx, resource)
			if err != nil {
				return nil, err
			}
			resource = current
		}
		return client.History(ctx, resource, period)
	}, func(points []proxmox.HistoryPoint) {
		s.detail.historyPeriod, s.detail.history = period, points
	})
}
