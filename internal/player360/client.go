// Package player360 is a small read-only client for the internal REST API of
// 360Player (https://app.360player.com), the club/team platform used by many
// Swedish football clubs.
//
// The API is undocumented; everything here was found from the web client.
// POST /api/v1/auth with username and password returns a Bearer token (no exp
// claim). Every request must carry X-Client-Version with the current web app
// version, otherwise the API answers 426 Upgrade Required; the client reads the
// version from the web app's index.html and refreshes it on a 426.
//
// Only GET requests are made, apart from the login.
package player360

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultAppURL is the production web app; the API lives under /api.
const DefaultAppURL = "https://app.360player.com"

// fallbackVersion is used when the version can't be read from index.html.
const fallbackVersion = "1.442.24"

// ErrAuth means the login was refused (wrong username or password).
var ErrAuth = errors.New("360player: login refused")

// Client talks to the API as one account. It is safe for concurrent use.
type Client struct {
	AppURL   string
	Username string
	Password string
	TimeZone string // sent as X-Time-Zone
	HTTP     *http.Client

	mu      sync.Mutex
	token   string
	account Account
	version string
}

// New returns a client with sensible defaults.
func New(username, password string) *Client {
	return &Client{
		AppURL:   DefaultAppURL,
		Username: username,
		Password: password,
		TimeZone: "Europe/Stockholm",
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

// APIError is a non-2xx answer from the API.
type APIError struct {
	Status  int
	Path    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("360player: GET %s: HTTP %d: %s", e.Path, e.Status, e.Message)
}

var reVersion = regexp.MustCompile(`"version"\s*:\s*"([0-9][0-9A-Za-z.+-]*)"`)

// clientVersionLocked returns the web app version, reading it from index.html once.
func (c *Client) clientVersionLocked(ctx context.Context, refresh bool) string {
	if c.version != "" && !refresh {
		return c.version
	}
	c.version = fallbackVersion
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.AppURL+"/", nil)
	if err != nil {
		return c.version
	}
	req.Header.Set("User-Agent", "360player-mcp")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return c.version
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if m := reVersion.FindSubmatch(data); m != nil {
		c.version = string(m[1])
	}
	return c.version
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, token, version string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.AppURL, "/")+"/api"+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "360player-mcp")
	req.Header.Set("X-Client-Version", version)
	if c.TimeZone != "" {
		req.Header.Set("X-Time-Zone", c.TimeZone)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("360player: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return 0, nil, fmt.Errorf("360player: %s %s: %w", method, path, err)
	}
	return resp.StatusCode, data, nil
}

// Login fetches a new token. It is called automatically; calling it directly
// checks the credentials.
func (c *Client) Login(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked(ctx)
}

func (c *Client) loginLocked(ctx context.Context) error {
	body, _ := json.Marshal(map[string]string{"username": c.Username, "password": c.Password})
	for attempt := 0; ; attempt++ {
		status, data, err := c.do(ctx, http.MethodPost, "/v1/auth", body, "", c.clientVersionLocked(ctx, attempt > 0))
		if err != nil {
			return err
		}
		if status == http.StatusUpgradeRequired && attempt == 0 {
			continue
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusBadRequest {
			return fmt.Errorf("%w: HTTP %d: %s", ErrAuth, status, apiMessage(data))
		}
		if status/100 != 2 {
			return &APIError{Status: status, Path: "/v1/auth", Message: apiMessage(data)}
		}
		var out struct {
			Token   string  `json:"token"`
			Account Account `json:"account"`
		}
		if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
			return fmt.Errorf("360player: login: no token in answer")
		}
		c.token, c.account = out.Token, out.Account
		return nil
	}
}

// Self returns the logged-in account (logging in if needed).
func (c *Client) Self(ctx context.Context) (Account, error) {
	if _, _, err := c.session(ctx, false, false); err != nil {
		return Account{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.account, nil
}

func (c *Client) session(ctx context.Context, relogin, refreshVersion bool) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if refreshVersion {
		c.clientVersionLocked(ctx, true)
	}
	if relogin || c.token == "" {
		if err := c.loginLocked(ctx); err != nil {
			return "", "", err
		}
	}
	return c.token, c.clientVersionLocked(ctx, false), nil
}

// Get fetches path (below /api, e.g. /v1/account-relations) and decodes JSON into out.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	p := path
	if len(query) > 0 {
		p += "?" + query.Encode()
	}
	relogin, refresh := false, false
	for attempt := 0; attempt < 3; attempt++ {
		token, version, err := c.session(ctx, relogin, refresh)
		if err != nil {
			return err
		}
		relogin, refresh = false, false
		status, data, err := c.do(ctx, http.MethodGet, p, nil, token, version)
		if err != nil {
			return err
		}
		switch {
		case status == http.StatusUnauthorized:
			relogin = true // token revoked or expired: log in again
			continue
		case status == http.StatusUpgradeRequired:
			refresh = true // the web app was updated: read the new version
			continue
		case status/100 != 2:
			return &APIError{Status: status, Path: path, Message: apiMessage(data)}
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("360player: GET %s: decoding answer: %w", path, err)
		}
		return nil
	}
	return &APIError{Status: http.StatusUnauthorized, Path: path, Message: "still refused after logging in again"}
}

func apiMessage(data []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != nil {
		return fmt.Sprint(e.Error)
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
