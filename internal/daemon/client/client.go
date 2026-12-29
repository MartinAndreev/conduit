// Package client provides a thin Go client for discovering and communicating
// with the local Conduit headless daemon over Unix domain socket or loopback HTTP+WS.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// APIError captures a structured non-2xx response returned by the daemon API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("daemon api error (%d %s): %s", e.StatusCode, e.Code, e.Message)
}

// Options controls transport selection for a Client.
type Options struct {
	// PreferUnixSocket selects the daemon's Unix domain socket when present.
	// Set false to force loopback HTTP+WS.
	PreferUnixSocket bool
	HTTPTimeout      time.Duration
}

// Client speaks HTTP and WebSocket to one running Conduit daemon instance.
type Client struct {
	info       domain.RuntimeInfo
	baseURL    string
	httpClient *http.Client
	wsClient   *http.Client
}

// Discover reads daemon.json from descriptorPath and constructs a Client.
func Discover(ctx context.Context, descriptorPath string, opts Options) (*Client, error) {
	info, err := lock.ReadDescriptor(ctx, descriptorPath)
	if err != nil {
		return nil, err
	}
	return New(info, opts)
}

const healthTimeout = 2 * time.Second

// DiscoverRunning finds the daemon that the descriptor names, when it is ready for
// work. The caller closes the client.
func DiscoverRunning(ctx context.Context, descriptorPath string) (*Client, domain.HealthStatus, bool) {
	for _, preferUnix := range []bool{true, false} {
		c, err := Discover(ctx, descriptorPath, Options{PreferUnixSocket: preferUnix, HTTPTimeout: 2 * healthTimeout})
		if err != nil {
			continue
		}
		healthCtx, cancel := context.WithTimeout(ctx, healthTimeout)
		health, err := c.Health(healthCtx)
		cancel()
		if err == nil && health.State == domain.StateRunning {
			return c, health, true
		}
		c.Close()
	}
	return nil, domain.HealthStatus{}, false
}

// New constructs a Client from a RuntimeInfo descriptor.
func New(info domain.RuntimeInfo, opts Options) (*Client, error) {
	timeout := opts.HTTPTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	var transport *http.Transport
	baseURL := strings.TrimRight(info.HTTPURL, "/")

	if opts.PreferUnixSocket && info.UnixSocket != "" {
		sockPath := info.UnixSocket
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		}
		baseURL = "http://conduit.local"
	} else {
		if baseURL == "" {
			return nil, errors.New("daemon runtime info has no reachable endpoint")
		}
		transport = &http.Transport{}
	}

	return &Client{
		info:       info,
		baseURL:    baseURL,
		httpClient: &http.Client{Transport: transport, Timeout: timeout},
		wsClient:   &http.Client{Transport: transport},
	}, nil
}

// RuntimeInfo returns the RuntimeInfo this client targets.
func (c *Client) RuntimeInfo() domain.RuntimeInfo { return c.info }

// Close releases idle HTTP transport connections.
func (c *Client) Close() {
	c.httpClient.CloseIdleConnections()
	c.wsClient.CloseIdleConnections()
}

func (c *Client) Health(ctx context.Context) (domain.HealthStatus, error) {
	var out domain.HealthStatus
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/health", nil, &out)
	return out, err
}

func (c *Client) StartupState(ctx context.Context) (domain.StartupState, error) {
	var out domain.StartupState
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/startup", nil, &out)
	return out, err
}

func (c *Client) StartStartup(ctx context.Context) (domain.StartupState, error) {
	var out domain.StartupState
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/startup/initialize", nil, &out)
	return out, err
}

func (c *Client) CancelStartup(ctx context.Context) (domain.StartupState, error) {
	var out domain.StartupState
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/startup/cancel", nil, &out)
	return out, err
}

func (c *Client) ReadCatalog(ctx context.Context) (domain.CatalogResponse, error) {
	var out domain.CatalogResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/projects", nil, &out)
	return out, err
}

func (c *Client) RegisterProject(ctx context.Context, path, baseDir string) (domain.RegistrationOutcomeDTO, error) {
	var out domain.RegistrationOutcomeDTO
	body := map[string]string{"path": path, "base_dir": baseDir}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects", body, &out)
	return out, err
}

func (c *Client) RestoreLastProject(ctx context.Context, appID projectdomain.ApplicationID) (domain.RestoreOutcomeDTO, error) {
	var out domain.RestoreOutcomeDTO
	path := "/api/v1/projects/last-opened?app=" + url.QueryEscape(string(appID))
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) RecordOpenedProject(ctx context.Context, appID projectdomain.ApplicationID, projectID projectdomain.ID) (domain.OpenedOutcomeDTO, error) {
	var out domain.OpenedOutcomeDTO
	body := map[string]any{"app": appID, "project_id": projectID}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects/open", body, &out)
	return out, err
}

type WSTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (c *Client) IssueWSTicket(ctx context.Context) (WSTicket, error) {
	var out WSTicket
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/ws-tickets", nil, &out)
	return out, err
}

// WorkInProgress is what stops when the daemon stops.
type WorkInProgress struct {
	RunningTurns  int `json:"running_turns"`
	OpenTerminals int `json:"open_terminals"`
}

// WorkInProgress fails for a daemon before 0.9.0, which can't tell.
func (c *Client) WorkInProgress(ctx context.Context) (WorkInProgress, error) {
	var out WorkInProgress
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/updates", nil, &out)
	return out, err
}

func (c *Client) Shutdown(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodPost, "/api/v1/shutdown", nil, nil)
}

// SubscribeOptions controls cursor resumption and authentication mode for WS events.
type SubscribeOptions struct {
	AfterCursor uint64
	InstanceID  domain.InstanceID
	// UseTicket issues a single-use WS ticket over HTTP instead of sending an
	// Authorization header on the WebSocket upgrade request.
	UseTicket bool
	// ExplicitTicket overrides UseTicket when testing ticket reuse/expiry.
	ExplicitTicket string
}

// EventStream wraps an active WebSocket connection receiving daemon Envelopes
// and tracks the last observed monotonic cursor for seamless reconnection.
type EventStream struct {
	conn       *websocket.Conn
	instanceID domain.InstanceID
	lastCursor uint64
}

func (c *Client) SubscribeEvents(ctx context.Context, opts SubscribeOptions) (*EventStream, error) {
	wsURL := strings.Replace(c.baseURL, "http://", "ws://", 1) + "/api/v1/events"
	query := url.Values{}
	if opts.AfterCursor > 0 {
		query.Set("after", strconv.FormatUint(opts.AfterCursor, 10))
	}
	if opts.InstanceID != "" {
		query.Set("instance_id", string(opts.InstanceID))
	}

	dialOpts := &websocket.DialOptions{
		HTTPClient: c.wsClient,
	}
	switch {
	case opts.ExplicitTicket != "":
		query.Set("ticket", opts.ExplicitTicket)
	case opts.UseTicket:
		issued, err := c.IssueWSTicket(ctx)
		if err != nil {
			return nil, err
		}
		query.Set("ticket", issued.Ticket)
	default:
		if c.info.AuthToken != "" {
			dialOpts.HTTPHeader = http.Header{
				"Authorization": []string{"Bearer " + c.info.AuthToken},
			}
		}
	}
	if encoded := query.Encode(); encoded != "" {
		wsURL += "?" + encoded
	}

	conn, resp, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		if resp != nil {
			defer resp.Body.Close()
			return nil, parseAPIError(resp)
		}
		return nil, err
	}
	return &EventStream{conn: conn, instanceID: opts.InstanceID, lastCursor: opts.AfterCursor}, nil
}

// ReconnectEvents opens a new EventStream resuming from the previous stream's
// last observed cursor and daemon instance identity.
func (c *Client) ReconnectEvents(ctx context.Context, prev *EventStream, useTicket bool) (*EventStream, error) {
	var opts SubscribeOptions
	opts.UseTicket = useTicket
	if prev != nil {
		opts.AfterCursor = prev.LastCursor()
		opts.InstanceID = prev.InstanceID()
	}
	return c.SubscribeEvents(ctx, opts)
}

func (s *EventStream) Next(ctx context.Context) (domain.Envelope, error) {
	var env domain.Envelope
	if err := wsjson.Read(ctx, s.conn, &env); err != nil {
		return domain.Envelope{}, err
	}
	if env.InstanceID != "" {
		s.instanceID = env.InstanceID
	}
	if env.Cursor > s.lastCursor {
		s.lastCursor = env.Cursor
	}
	return env, nil
}

// LastCursor returns the highest monotonic cursor delivered on this stream.
func (s *EventStream) LastCursor() uint64 { return s.lastCursor }

// InstanceID returns the daemon instance identity observed on this stream.
func (s *EventStream) InstanceID() domain.InstanceID { return s.instanceID }

func (s *EventStream) Close() error {
	return s.conn.Close(websocket.StatusNormalClosure, "client_closed")
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if c.info.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.info.AuthToken)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func parseAPIError(resp *http.Response) error {
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&payload)
	if payload.Error.Code == "" {
		payload.Error.Code = http.StatusText(resp.StatusCode)
	}
	return &APIError{
		StatusCode: resp.StatusCode,
		Code:       payload.Error.Code,
		Message:    payload.Error.Message,
	}
}
