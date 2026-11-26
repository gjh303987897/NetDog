// Package proxmox manages Proxmox VE guests, tasks, and consoles over HTTPS.
package proxmox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"netdog/internal/domain"
)

const (
	maxInventoryBytes = 4 << 20
	maxLogBytes       = 1 << 20
	taskLimit         = 60
	LogPageSize       = 200
)

var (
	ErrAuthentication = errors.New("Proxmox rejected the API token.")
	ErrPermission     = errors.New("The Proxmox API token lacks permission for this resource.")
	ErrResponse       = errors.New("Proxmox returned an invalid API response.")
	ErrResponseSize   = errors.New("The Proxmox response is too large.")
	ErrTLS            = errors.New("Could not verify the Proxmox certificate. Check the address or import its CA certificate.")
	ErrConnection     = errors.New("Could not reach the Proxmox HTTPS API.")
	ErrInvalidCA      = errors.New("Choose a valid PEM CA certificate.")
)

type Client struct {
	endpoint url.URL
	auth     string
	http     *http.Client
}

func caPool(pem string) (*x509.CertPool, error) {
	if strings.TrimSpace(pem) == "" {
		return nil, nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(pem)) {
		return nil, ErrInvalidCA
	}
	return pool, nil
}

func ValidateCA(pem string) error {
	if strings.TrimSpace(pem) == "" {
		return ErrInvalidCA
	}
	_, err := caPool(pem)
	return err
}

func New(config domain.ProxmoxConnection, dial func(context.Context, string, string) (net.Conn, error)) (*Client, error) {
	config, err := config.Normalize()
	if err != nil {
		return nil, err
	}
	endpoint, err := domain.ProxmoxEndpoint(config.Endpoint)
	if err != nil {
		return nil, err
	}
	roots, err := caPool(config.CA)
	if err != nil {
		return nil, err
	}
	if dial == nil {
		dial = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	}
	transport := &http.Transport{
		DialContext:            dial,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		TLSHandshakeTimeout:    6 * time.Second,
		IdleConnTimeout:        30 * time.Second,
		MaxIdleConnsPerHost:    2,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &Client{
		endpoint: *endpoint,
		auth:     "PVEAPIToken=" + config.TokenID + "=" + config.TokenSecret,
		http: &http.Client{
			Transport: transport,
			Timeout:   12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

// Missing metrics stay nil so offline nodes and unavailable guest statistics
// aren't shown as zero usage.
type Resource struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Node     string   `json:"node"`
	Name     string   `json:"name"`
	Storage  string   `json:"storage"`
	Status   string   `json:"status"`
	VMID     int      `json:"vmid"`
	CPU      *float64 `json:"cpu"`
	MaxCPU   *float64 `json:"maxcpu"`
	Memory   *int64   `json:"mem"`
	MaxMem   *int64   `json:"maxmem"`
	Disk     *int64   `json:"disk"`
	MaxDisk  *int64   `json:"maxdisk"`
	Tags     string   `json:"tags"`
	Content  string   `json:"content"`
	Template Flag     `json:"template"`
	Shared   Flag     `json:"shared"`
	HAState  string   `json:"hastate"`
}

func (r Resource) GuestKey() string { return domain.ProxmoxGuestKey(r.Type, r.VMID) }

func (r Resource) Label() string {
	if r.GuestKey() != "" {
		if r.Name != "" {
			return r.Name
		}
		return strconv.Itoa(r.VMID)
	}
	if r.Storage != "" {
		return r.Storage
	}
	return r.Node
}

type Task struct {
	UPID      string `json:"upid"`
	Node      string `json:"node"`
	Type      string `json:"type"`
	GuestID   string `json:"id"`
	StartTime int64  `json:"starttime"`
	EndTime   int64  `json:"endtime"`
	Status    string `json:"status"`
	User      string `json:"user"`
	TokenID   string `json:"tokenid"`
}

func (t Task) Running() bool {
	return strings.EqualFold(t.Status, "running") || (t.Status == "" && t.EndTime == 0)
}

func (t Task) Failed() bool {
	status := strings.ToUpper(t.Status)
	return !t.Running() && status != "" && status != "OK" && !strings.HasPrefix(status, "WARNINGS")
}

func (t Task) AuthID() string {
	if t.TokenID != "" && !strings.Contains(t.User, "!") {
		return t.User + "!" + t.TokenID
	}
	return t.User
}

type TaskFilter string

const (
	TasksRunning TaskFilter = "running"
	TasksFailed  TaskFilter = "failed"
	TasksBackup  TaskFilter = "backup"
)

type LogLine struct {
	Number int    `json:"n"`
	Text   string `json:"t"`
}

type LogPage struct {
	Lines []LogLine
	More  bool
	Total int64
}

func (c *Client) Resources(ctx context.Context) ([]Resource, error) {
	return c.resources(ctx, nil)
}

func (c *Client) resources(ctx context.Context, params url.Values) ([]Resource, error) {
	var items []Resource
	_, err := c.get(ctx, "/cluster/resources", params, maxInventoryBytes, &items)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(item Resource) bool {
		switch item.Type {
		case "qemu", "lxc":
			return item.GuestKey() == "" || !validNode(item.Node)
		case "node", "storage":
			return item.ID == "" || !validNode(item.Node)
		default:
			return true
		}
	})
	slices.SortStableFunc(items, func(a, b Resource) int {
		return strings.Compare(strings.ToLower(a.Label()), strings.ToLower(b.Label()))
	})
	return items, nil
}

// Tasks reads cluster history, or the selected node's history with an optional
// VMID filter. The latter also works with a node-scoped auditor.
func (c *Client) Tasks(ctx context.Context, node string, vmid int) ([]Task, error) {
	return c.FilteredTasks(ctx, node, vmid, "")
}

func (c *Client) FilteredTasks(ctx context.Context, node string, vmid int, filter TaskFilter) ([]Task, error) {
	return c.filteredTasks(ctx, node, vmid, filter, false)
}

func (c *Client) filteredTasks(ctx context.Context, node string, vmid int, filter TaskFilter, failedBackups bool) ([]Task, error) {
	path := "/cluster/tasks"
	var params url.Values
	if node == "" && vmid != 0 {
		return nil, ErrResponse
	}
	if node != "" {
		if !validNode(node) || (vmid != 0 && domain.ProxmoxGuestKey("qemu", vmid) == "") {
			return nil, ErrResponse
		}
		path = "/nodes/" + node + "/tasks"
		params = url.Values{"source": {"all"}, "limit": {strconv.Itoa(taskLimit)}}
		if vmid > 0 {
			params.Set("vmid", strconv.Itoa(vmid))
		}
		switch filter {
		case TasksRunning:
			params.Set("source", "active")
		case TasksFailed:
			params.Set("errors", "1")
		case TasksBackup:
			params.Set("typefilter", "vzdump")
			if failedBackups {
				params.Set("errors", "1")
			}
		}
	}
	var tasks []Task
	_, err := c.get(ctx, path, params, maxInventoryBytes, &tasks)
	if err != nil {
		return nil, err
	}
	tasks = slices.DeleteFunc(tasks, func(task Task) bool {
		if !validTask(task) {
			return true
		}
		switch filter {
		case TasksRunning:
			return !task.Running()
		case TasksFailed:
			return !task.Failed()
		case TasksBackup:
			return task.Type != "vzdump" || failedBackups && !task.Failed()
		default:
			return false
		}
	})
	slices.SortStableFunc(tasks, func(a, b Task) int {
		switch {
		case a.StartTime > b.StartTime:
			return -1
		case a.StartTime < b.StartTime:
			return 1
		default:
			return 0
		}
	})
	return tasks[:min(taskLimit, len(tasks))], nil
}

func (c *Client) TaskLog(ctx context.Context, task Task, offset int) (LogPage, error) {
	if !validTask(task) || offset < 0 {
		return LogPage{}, ErrResponse
	}
	path := "/nodes/" + task.Node + "/tasks/" + task.UPID + "/log"
	params := url.Values{"start": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(LogPageSize)}}
	var lines []LogLine
	total, err := c.get(ctx, path, params, maxLogBytes, &lines)
	if err != nil {
		return LogPage{}, err
	}
	count := len(lines)
	return LogPage{
		Lines: lines[:min(LogPageSize, count)],
		More:  count >= LogPageSize && (total < 0 || total-int64(offset) > LogPageSize),
		Total: total,
	}, nil
}

var nodeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$`)

func validNode(node string) bool { return nodeName.MatchString(node) }

func validTask(task Task) bool {
	return validNode(task.Node) && len(task.UPID) <= 1024 &&
		strings.HasPrefix(task.UPID, "UPID:"+task.Node+":") &&
		!strings.ContainsAny(task.UPID, "/\\\x00\r\n")
}

// ConsoleURL points to the PVE browser's guest console. PVE authenticates the
// browser separately. API credentials never enter this URL.
func ConsoleURL(address string, guest Resource) (string, error) {
	endpoint, err := domain.ProxmoxEndpoint(address)
	if err != nil {
		return "", err
	}
	if guest.GuestKey() == "" || !validNode(guest.Node) {
		return "", ErrResponse
	}
	console, viewer := "kvm", "novnc"
	if guest.Type == "lxc" {
		console, viewer = "lxc", "xtermjs"
	}
	endpoint.Path = "/"
	endpoint.RawQuery = url.Values{
		"console": {console}, "vmid": {strconv.Itoa(guest.VMID)}, "node": {guest.Node},
		"vmname": {guest.Name}, viewer: {"1"},
	}.Encode()
	return endpoint.String(), nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, limit int64, out any) (int64, error) {
	return c.request(ctx, http.MethodGet, path, query, nil, limit, out)
}

func (c *Client) request(ctx context.Context, method, path string, query, form url.Values, limit int64, out any) (int64, error) {
	target := c.endpoint
	target.Path = "/api2/json" + path
	target.RawQuery = query.Encode()
	var bodyReader io.Reader
	if form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bodyReader)
	if err != nil {
		return -1, ErrConnection
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var certErr *tls.CertificateVerificationError
		switch {
		case ctx.Err() != nil:
			return -1, ctx.Err()
		case errors.As(err, &certErr):
			return -1, ErrTLS
		default:
			return -1, ErrConnection
		}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return -1, ErrAuthentication
	case http.StatusForbidden:
		return -1, ErrPermission
	default:
		return -1, HTTPError{Status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return -1, ctx.Err()
		}
		return -1, ErrConnection
	}
	if int64(len(body)) > limit {
		return -1, ErrResponseSize
	}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Total json.Number     `json:"total"`
	}
	if json.Unmarshal(body, &envelope) != nil || len(envelope.Data) == 0 ||
		string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, out) != nil {
		return -1, ErrResponse
	}
	total, err := envelope.Total.Int64()
	if err != nil {
		total = -1
	}
	return total, nil
}

type HTTPError struct{ Status int }

func (e HTTPError) Error() string { return fmt.Sprintf("Proxmox HTTP %d", e.Status) }
