package runtimeclient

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
	"path"
	"strconv"
	"strings"
	"time"

	"microgarden/internal/agentproto"
)

var ErrUnavailable = errors.New("runtime agent unavailable")

type Client struct {
	socket string
	http   *http.Client
}

func New(socket string) *Client {
	socket = strings.TrimSpace(socket)
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if socket == "" {
				return nil, ErrUnavailable
			}
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		},
		DisableCompression: true,
	}
	return &Client{socket: socket, http: &http.Client{Transport: transport, Timeout: 10 * time.Minute}}
}

func (c *Client) Configured() bool { return c != nil && c.socket != "" }

func (c *Client) request(ctx context.Context, method, endpoint string, input, output any) error {
	if !c.Configured() {
		return ErrUnavailable
	}
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://microgarden-agent"+endpoint, body)
	if err != nil {
		return err
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &payload)
		if payload.Error == "" {
			payload.Error = strings.TrimSpace(string(data))
		}
		if payload.Error == "" {
			payload.Error = resp.Status
		}
		return fmt.Errorf("runtime agent: %s", payload.Error)
	}
	if output == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(output)
}

func (c *Client) Health(ctx context.Context) (agentproto.AgentHealth, error) {
	var value agentproto.AgentHealth
	err := c.request(ctx, http.MethodGet, "/v1/health", nil, &value)
	return value, err
}

func (c *Client) Reconcile(ctx context.Context, applications []agentproto.ApplicationSpec, knownImages []string) (agentproto.ReconcileResponse, error) {
	var value agentproto.ReconcileResponse
	err := c.request(ctx, http.MethodPost, "/v1/reconcile", agentproto.ReconcileRequest{Applications: applications, KnownImages: knownImages}, &value)
	return value, err
}

func (c *Client) Status(ctx context.Context, applicationID string) (agentproto.RuntimeStatus, error) {
	var value agentproto.RuntimeStatus
	endpoint := "/v1/applications/" + url.PathEscape(applicationID) + "/status"
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Restart(ctx context.Context, applicationID string) (agentproto.RuntimeStatus, error) {
	var value agentproto.RuntimeStatus
	endpoint := "/v1/applications/" + url.PathEscape(applicationID) + "/restart"
	err := c.request(ctx, http.MethodPost, endpoint, nil, &value)
	return value, err
}

func (c *Client) Logs(ctx context.Context, applicationID string, tail int) (agentproto.LogsResponse, error) {
	if tail < 1 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	var value agentproto.LogsResponse
	endpoint := path.Join("/v1/applications", applicationID, "logs") + "?tail=" + strconv.Itoa(tail)
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Storage(ctx context.Context, applicationID string) (agentproto.StorageInfo, error) {
	var value agentproto.StorageInfo
	endpoint := path.Join("/v1/applications", applicationID, "storage")
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Snapshot(ctx context.Context, applicationID, reason string) (agentproto.SnapshotInfo, error) {
	var value agentproto.SnapshotInfo
	endpoint := path.Join("/v1/applications", applicationID, "snapshots")
	err := c.request(ctx, http.MethodPost, endpoint, agentproto.SnapshotRequest{Reason: reason}, &value)
	return value, err
}

func (c *Client) RestoreSnapshot(ctx context.Context, applicationID, snapshotID string) (agentproto.SnapshotInfo, error) {
	var value agentproto.SnapshotInfo
	endpoint := path.Join("/v1/applications", applicationID, "snapshots", snapshotID, "restore")
	err := c.request(ctx, http.MethodPost, endpoint, nil, &value)
	return value, err
}

func (c *Client) Cleanup(ctx context.Context, knownImages []string) (agentproto.CleanupReport, error) {
	var value agentproto.CleanupReport
	err := c.request(ctx, http.MethodPost, "/v1/cleanup", agentproto.CleanupRequest{KnownImages: knownImages}, &value)
	return value, err
}
