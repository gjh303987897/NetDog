package app

import (
	"encoding/json"
	"fmt"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

type syncConflict struct {
	Kind  string
	Label string
}

func mergeSyncedState(base, local, remote store.State, preferRemote bool) (store.State, []syncConflict) {
	var conflicts []syncConflict
	local.Hosts, conflicts = mergeList("host", "host", base.Hosts, local.Hosts, remote.Hosts,
		func(host domain.Host) string { return host.ID }, func(host domain.Host) string { return host.Label }, preferRemote, conflicts)
	local.Keys, conflicts = mergeList("key", "key", base.Keys, local.Keys, remote.Keys,
		func(key domain.SSHKey) string { return key.ID }, func(key domain.SSHKey) string { return key.DisplayName() }, preferRemote, conflicts)
	local.Snippets, conflicts = mergeList("snippet", "snippet", base.Snippets, local.Snippets, remote.Snippets,
		func(item domain.Snippet) string { return item.ID }, func(item domain.Snippet) string { return item.DisplayName() }, preferRemote, conflicts)
	local.Known, conflicts = mergeList("known host", "known", base.Known, local.Known, remote.Known,
		func(item domain.KnownHost) string { return item.ID }, func(item domain.KnownHost) string { return item.Address() }, preferRemote, conflicts)
	local.Ports, conflicts = mergeList("forward", "forward", base.Ports, local.Ports, remote.Ports,
		func(item domain.PortForward) string { return item.ID }, func(item domain.PortForward) string { return item.Label }, preferRemote, conflicts)
	if jsonEqual(base.Settings, remote.Settings) {
		local.Settings = remote.Settings
	}
	return local, conflicts
}

func mergeList[T any](
	kind, label string,
	base, local, remote []T,
	id func(T) string,
	display func(T) string,
	preferRemote bool,
	conflicts []syncConflict,
) ([]T, []syncConflict) {
	baseMap := toMap(base, id)
	localMap := toMap(local, id)
	remoteMap := toMap(remote, id)
	var out []T
	seen := map[string]bool{}
	appendLocal := func(item T) {
		key := id(item)
		if !seen[key] {
			seen[key] = true
			out = append(out, item)
		}
	}
	for _, item := range local {
		key := id(item)
		remoteItem, remoteOK := remoteMap[key]
		baseItem, baseOK := baseMap[key]
		switch {
		case !remoteOK:
			if baseOK && !jsonEqual(item, baseItem) {
				if !preferRemote {
					appendLocal(item)
				}
			}
		case !baseOK:
			if jsonEqual(item, remoteItem) {
				appendLocal(item)
			} else {
				conflicts = append(conflicts, syncConflict{Kind: kind, Label: display(item)})
				if preferRemote {
					appendLocal(remoteItem)
				} else {
					appendLocal(item)
				}
			}
		case jsonEqual(item, remoteItem):
			appendLocal(item)
		case jsonEqual(item, baseItem):
			appendLocal(remoteItem)
		case jsonEqual(remoteItem, baseItem):
			appendLocal(item)
		default:
			conflicts = append(conflicts, syncConflict{Kind: kind, Label: display(item)})
			if preferRemote {
				appendLocal(remoteItem)
			} else {
				appendLocal(item)
			}
		}
	}
	for _, item := range remote {
		key := id(item)
		if seen[key] {
			continue
		}
		baseItem, baseOK := baseMap[key]
		_, localOK := localMap[key]
		if !localOK {
			if !baseOK || !jsonEqual(item, baseItem) {
				appendLocal(item)
			}
		}
	}
	_ = label
	return out, conflicts
}

func toMap[T any](items []T, id func(T) string) map[string]T {
	out := make(map[string]T, len(items))
	for _, item := range items {
		out[id(item)] = item
	}
	return out
}

func jsonEqual(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

func (a *App) conflictMessage(conflicts []syncConflict) string {
	var text string
	kinds := map[string]string{
		"host": "Hosts", "key": "Keychain", "snippet": "Snippets",
		"known host": "Known Hosts", "forward": "Port Forwarding",
	}
	for i, conflict := range conflicts {
		if i >= 6 {
			text += "\n…"
			break
		}
		text += fmt.Sprintf("\n%s: %s", a.T(kinds[conflict.Kind]), conflict.Label)
	}
	return text
}
