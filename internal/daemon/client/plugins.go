package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// WithTimeout returns a client of the same daemon for calls that take longer,
// like a download from Git.
func (c *Client) WithTimeout(timeout time.Duration) *Client {
	patient := *c
	patient.httpClient = &http.Client{Transport: c.httpClient.Transport, Timeout: timeout}
	return &patient
}

func pluginPath(pluginID, rest string) string {
	return "/api/v1/plugins/" + url.PathEscape(pluginID) + rest
}

func (c *Client) ListPlugins(ctx context.Context) ([]plugins.RuntimeSnapshot, []string, error) {
	var out struct {
		Plugins  []plugins.RuntimeSnapshot `json:"plugins"`
		Warnings []string                  `json:"warnings"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/plugins", nil, &out)
	return out.Plugins, out.Warnings, err
}

// PreviewPlugin fetches a plugin and describes it. It is not installed yet.
func (c *Client) PreviewPlugin(ctx context.Context, address, version string) (plugins.StagedInstall, error) {
	var out plugins.StagedInstall
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plugins/install/preview", map[string]string{"address": address, "version": version}, &out)
	return out, err
}

// InstallPlugin installs a previewed plugin without an approval. Only a person
// can approve it, in the app.
func (c *Client) InstallPlugin(ctx context.Context, staged plugins.StagedInstall) (plugins.RuntimeSnapshot, error) {
	var out plugins.RuntimeSnapshot
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plugins/install", map[string]string{"install_id": staged.InstallID, "content_hash": staged.Preview.ContentHash}, &out)
	return out, err
}

func (c *Client) CancelPluginInstall(ctx context.Context, installID string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/v1/plugins/install/cancel", map[string]string{"install_id": installID}, nil)
}

func (c *Client) CheckPluginUpdates(ctx context.Context) ([]plugins.UpdateCheck, error) {
	var out struct {
		Updates []plugins.UpdateCheck `json:"updates"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plugins/updates/check", nil, &out)
	return out.Updates, err
}

func (c *Client) UpdatePlugin(ctx context.Context, pluginID, version string) (plugins.UpdateResult, error) {
	var out plugins.UpdateResult
	err := c.doJSON(ctx, http.MethodPost, pluginPath(pluginID, "/update"), map[string]string{"version": version}, &out)
	return out, err
}

// RemovePlugin does not remove a plugin with saved connections. Only a person can
// do that, in the app.
func (c *Client) RemovePlugin(ctx context.Context, pluginID string, deleteData bool) error {
	return c.doJSON(ctx, http.MethodDelete, pluginPath(pluginID, "?delete_data="+strconv.FormatBool(deleteData)), nil, nil)
}

// LinkPlugin uses the plugin in a folder of its author without copying it.
func (c *Client) LinkPlugin(ctx context.Context, path string) (plugins.RuntimeSnapshot, error) {
	var out plugins.RuntimeSnapshot
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plugins/development", map[string]string{"path": path}, &out)
	return out, err
}

func (c *Client) PluginLogs(ctx context.Context, pluginID string) (plugins.PluginLogs, error) {
	var out plugins.PluginLogs
	err := c.doJSON(ctx, http.MethodGet, pluginPath(pluginID, "/logs"), nil, &out)
	return out, err
}
