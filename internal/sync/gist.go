package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"netdog/internal/store"
)

const (
	fileName       = "netdog-vault.json"
	legacyFileName = "netcatty-vault.json"
)

// Client talks to the GitHub Gist API.
type Client struct {
	Token  string
	GistID string
	Server string
	HTTP   *http.Client
}

type gistFile struct {
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	RawURL    string `json:"raw_url,omitempty"`
}

type gist struct {
	ID        string              `json:"id"`
	UpdatedAt time.Time           `json:"updated_at"`
	Files     map[string]gistFile `json:"files"`
}

// Upload writes the state to the configured gist, creating one if needed.
func (c *Client) Upload(ctx context.Context, state store.State) (string, error) {
	if c.Token == "" {
		return "", fmt.Errorf("GitHub token is required")
	}
	data, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	method, endpoint, name := http.MethodPost, c.url("/gists"), fileName
	if c.GistID != "" {
		method, endpoint = http.MethodPatch, c.url("/gists/"+c.GistID)
		current, err := c.readGist(ctx)
		if err != nil {
			return "", err
		}
		if _, ok := current.Files[fileName]; !ok {
			// Keep updating the file expected by older clients of this gist.
			if _, ok := current.Files[legacyFileName]; ok {
				name = legacyFileName
			}
		}
	}
	payload := map[string]any{
		"description": "NetDog vault sync",
		"public":      false,
		"files": map[string]any{
			name: map[string]string{"content": string(data)},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	c.headers(req)
	resp, err := c.http().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", responseError(resp)
	}
	var out gist
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Download reads and decodes the configured gist.
func (c *Client) Download(ctx context.Context) (store.State, time.Time, error) {
	if c.Token == "" {
		return store.State{}, time.Time{}, fmt.Errorf("GitHub token is required")
	}
	if c.GistID == "" {
		return store.State{}, time.Time{}, fmt.Errorf("gist ID is required")
	}
	out, err := c.readGist(ctx)
	if err != nil {
		return store.State{}, time.Time{}, err
	}
	file, ok := out.Files[fileName]
	if !ok {
		file, ok = out.Files[legacyFileName]
	}
	if !ok {
		return store.State{}, time.Time{}, fmt.Errorf("gist has no %s", fileName)
	}
	content := file.Content
	if file.Truncated && file.RawURL != "" {
		raw, err := c.fetchRaw(ctx, file.RawURL)
		if err != nil {
			return store.State{}, time.Time{}, err
		}
		content = raw
	}
	var state store.State
	if err := json.Unmarshal([]byte(content), &state); err != nil {
		return store.State{}, time.Time{}, fmt.Errorf("decode synced vault: %w", err)
	}
	return state, out.UpdatedAt, nil
}

func (c *Client) readGist(ctx context.Context) (gist, error) {
	var out gist
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/gists/"+c.GistID), nil)
	if err != nil {
		return out, err
	}
	c.headers(req)
	resp, err := c.http().Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, responseError(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	return out, nil
}

func (c *Client) fetchRaw(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	c.headers(req)
	resp, err := c.http().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", responseError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return string(data), err
}

func (c *Client) url(path string) string {
	server := strings.TrimRight(c.Server, "/")
	if server == "" {
		server = "https://api.github.com"
	}
	return server + path
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Client) headers(req *http.Request) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
}

func responseError(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	message := strings.TrimSpace(string(data))
	if message == "" {
		message = resp.Status
	}
	return fmt.Errorf("gist API: %s", message)
}
