package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	ErrGuestMissing = errors.New("The guest is no longer visible in the Proxmox inventory.")
	ErrGuestState   = errors.New("The guest is not in a state that allows this action.")
)

// Flag accepts the JSON boolean and the numeric representation used by some
// Proxmox endpoints and releases.
type Flag bool

func (f *Flag) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "1", `"1"`:
		*f = true
	case "0", `"0"`:
		*f = false
	default:
		return json.Unmarshal(raw, (*bool)(f))
	}
	return nil
}

func (c *Client) ResolveGuest(ctx context.Context, guest Resource) (Resource, error) {
	key := guest.GuestKey()
	if key == "" {
		return Resource{}, ErrResponse
	}
	items, err := c.resources(ctx, url.Values{"type": {"vm"}})
	if err != nil {
		return Resource{}, err
	}
	for _, item := range items {
		if item.GuestKey() == key {
			return item, nil
		}
	}
	return Resource{}, ErrGuestMissing
}

func guestPath(guest Resource) (string, error) {
	if guest.GuestKey() == "" || !validNode(guest.Node) {
		return "", ErrResponse
	}
	return "/nodes/" + guest.Node + "/" + guest.Type + "/" + strconv.Itoa(guest.VMID), nil
}

type PowerAction string

const (
	PowerStart    PowerAction = "start"
	PowerShutdown PowerAction = "shutdown"
	PowerReboot   PowerAction = "reboot"
)

func (a PowerAction) Allowed(guest Resource) bool {
	if guest.GuestKey() == "" || guest.Template {
		return false
	}
	switch a {
	case PowerStart:
		return guest.Status == "stopped"
	case PowerShutdown, PowerReboot:
		return guest.Status == "running"
	default:
		return false
	}
}

func (c *Client) GuestCanPower(ctx context.Context, guest Resource) (bool, error) {
	if guest.GuestKey() == "" {
		return false, ErrResponse
	}
	path := "/vms/" + strconv.Itoa(guest.VMID)
	var permissions map[string]map[string]Flag
	_, err := c.get(ctx, "/access/permissions", url.Values{"path": {path}}, 64<<10, &permissions)
	if err != nil {
		return false, err
	}
	// The value describes propagation, not whether the privilege is granted.
	_, granted := permissions[path]["VM.PowerMgmt"]
	return granted, nil
}

func (c *Client) GuestPower(ctx context.Context, guest Resource, action PowerAction) (Task, error) {
	path, err := guestPath(guest)
	if err != nil {
		return Task{}, err
	}
	if !action.Allowed(guest) {
		return Task{}, ErrGuestState
	}
	task := Task{GuestID: strconv.Itoa(guest.VMID), Status: "running", StartTime: time.Now().Unix()}
	_, err = c.request(ctx, http.MethodPost, path+"/status/"+string(action), nil, url.Values{}, 64<<10, &task.UPID)
	if err != nil {
		return Task{}, err
	}
	// The worker's node comes from its UPID. A task can be created on a node
	// other than the one the last inventory reported.
	parts := strings.Split(task.UPID, ":")
	if len(parts) < 8 || parts[6] != task.GuestID {
		return Task{}, ErrResponse
	}
	task.Node, task.Type = parts[1], parts[5]
	if !validTask(task) || !powerTaskMatches(task.Type, action) {
		return Task{}, ErrResponse
	}
	return task, nil
}

type TaskStatus struct {
	Status     string `json:"status"`
	ExitStatus string `json:"exitstatus"`
}

func (s TaskStatus) Running() bool { return s.Status == "running" }

func (c *Client) TaskStatus(ctx context.Context, task Task) (TaskStatus, error) {
	if !validTask(task) {
		return TaskStatus{}, ErrResponse
	}
	var status TaskStatus
	_, err := c.get(ctx, "/nodes/"+task.Node+"/tasks/"+task.UPID+"/status", nil, 64<<10, &status)
	if err == nil && status.Status != "running" && status.Status != "stopped" {
		err = ErrResponse
	}
	return status, err
}

// MatchPowerTask reconciles a submitted request whose response was lost.
// An ambiguous match is left unconfirmed, even if the guest changed state.
func MatchPowerTask(tasks []Task, guest Resource, action PowerAction, authID string, since time.Time) (Task, bool) {
	var match Task
	earliest, latest := since.Add(-5*time.Second).Unix(), since.Add(35*time.Second).Unix()
	for _, task := range tasks {
		if !validTask(task) || task.GuestID != strconv.Itoa(guest.VMID) || task.AuthID() != authID ||
			task.StartTime < earliest || task.StartTime > latest ||
			strings.HasPrefix(task.Type, "qm") && guest.Type != "qemu" ||
			strings.HasPrefix(task.Type, "vz") && guest.Type != "lxc" {
			continue
		}
		// HA-managed guests can return a worker that submits an HA request.
		if !powerTaskMatches(task.Type, action) {
			continue
		}
		if match.UPID != "" {
			return Task{}, false
		}
		match = task
	}
	return match, match.UPID != ""
}

func powerTaskMatches(kind string, action PowerAction) bool {
	switch kind {
	case "qmstart", "vzstart", "hastart":
		return action == PowerStart
	case "qmshutdown", "vzshutdown", "hastop", "hashutdown":
		return action == PowerShutdown
	case "qmreboot", "vzreboot", "hareboot":
		return action == PowerReboot
	default:
		return false
	}
}

func (c *Client) GuestAddresses(ctx context.Context, guest Resource) ([]string, error) {
	path, err := guestPath(guest)
	if err != nil {
		return nil, err
	}
	type iface struct {
		Addresses []struct {
			IP string `json:"ip-address"`
		} `json:"ip-addresses"`
		Inet  string `json:"inet"`
		Inet6 string `json:"inet6"`
	}
	var interfaces []iface
	if guest.Type == "qemu" {
		var result struct {
			Interfaces []iface `json:"result"`
		}
		_, err = c.get(ctx, path+"/agent/network-get-interfaces", nil, maxLogBytes, &result)
		interfaces = result.Interfaces
	} else {
		_, err = c.get(ctx, path+"/interfaces", nil, maxLogBytes, &interfaces)
	}
	if err != nil {
		return nil, err
	}
	var addresses []string
	for _, item := range interfaces {
		addresses = append(addresses, item.Inet, item.Inet6)
		for _, ip := range item.Addresses {
			addresses = append(addresses, ip.IP)
		}
	}
	return cleanGuestAddresses(addresses), nil
}

func cleanGuestAddresses(values []string) []string {
	var out []string
	for _, value := range values {
		address, _, _ := strings.Cut(value, "/")
		ip, err := netip.ParseAddr(address)
		if err == nil {
			ip = ip.Unmap()
			if ip.IsGlobalUnicast() && ip.Zone() == "" && !slices.Contains(out, ip.String()) {
				out = append(out, ip.String())
			}
		}
	}
	return out
}
