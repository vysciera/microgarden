package microflowerclient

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

	"microgarden/internal/microflowerproto"
)

var ErrUnavailable = errors.New("microflower unavailable")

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
	return &Client{socket: socket, http: &http.Client{Transport: transport, Timeout: 30 * time.Second}}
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
	req, err := http.NewRequestWithContext(ctx, method, "http://microflower"+endpoint, body)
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
		return fmt.Errorf("microflower: %s", payload.Error)
	}
	if output == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(output)
}

func (c *Client) Health(ctx context.Context) (microflowerproto.AgentHealth, error) {
	var value microflowerproto.AgentHealth
	err := c.request(ctx, http.MethodGet, "/v1/health", nil, &value)
	return value, err
}

func (c *Client) Reconcile(ctx context.Context, applications []microflowerproto.ApplicationSpec, knownImages []string, managementHostname, targetApplicationID, restoreSnapshotID string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	err := c.request(ctx, http.MethodPost, "/v1/reconcile", microflowerproto.ReconcileRequest{Applications: applications, KnownImages: knownImages, ManagementHostname: managementHostname, TargetApplicationID: targetApplicationID, RestoreSnapshotID: restoreSnapshotID}, &payload)
	return payload.Job, err
}

func (c *Client) Status(ctx context.Context, applicationID string) (microflowerproto.RuntimeStatus, error) {
	var value microflowerproto.RuntimeStatus
	endpoint := "/v1/applications/" + url.PathEscape(applicationID) + "/status"
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Restart(ctx context.Context, applicationID string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	endpoint := "/v1/applications/" + url.PathEscape(applicationID) + "/restart"
	err := c.request(ctx, http.MethodPost, endpoint, nil, &payload)
	return payload.Job, err
}

func (c *Client) Logs(ctx context.Context, applicationID string, tail int) (microflowerproto.LogsResponse, error) {
	if tail < 1 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	var value microflowerproto.LogsResponse
	endpoint := path.Join("/v1/applications", applicationID, "logs") + "?tail=" + strconv.Itoa(tail)
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Storage(ctx context.Context, applicationID string) (microflowerproto.StorageInfo, error) {
	var value microflowerproto.StorageInfo
	endpoint := path.Join("/v1/applications", applicationID, "storage")
	err := c.request(ctx, http.MethodGet, endpoint, nil, &value)
	return value, err
}

func (c *Client) Snapshot(ctx context.Context, applicationID, reason string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	endpoint := path.Join("/v1/applications", applicationID, "snapshots")
	err := c.request(ctx, http.MethodPost, endpoint, microflowerproto.SnapshotRequest{Reason: reason}, &payload)
	return payload.Job, err
}

func (c *Client) RestoreSnapshot(ctx context.Context, applicationID, snapshotID string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	endpoint := path.Join("/v1/applications", applicationID, "snapshots", snapshotID, "restore")
	err := c.request(ctx, http.MethodPost, endpoint, nil, &payload)
	return payload.Job, err
}

func (c *Client) ResetData(ctx context.Context, applicationID string, snapshotFirst bool) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	endpoint := path.Join("/v1/applications", applicationID, "data", "reset")
	err := c.request(ctx, http.MethodPost, endpoint, microflowerproto.DataResetRequest{SnapshotFirst: snapshotFirst}, &payload)
	return payload.Job, err
}

func (c *Client) Jobs(ctx context.Context, applicationID string, limit int) ([]microflowerproto.Job, error) {
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var payload struct {
		Jobs []microflowerproto.Job `json:"jobs"`
	}
	endpoint := "/v1/jobs"
	if strings.TrimSpace(applicationID) != "" {
		endpoint = path.Join("/v1/applications", applicationID, "jobs")
	}
	endpoint += "?limit=" + strconv.Itoa(limit)
	err := c.request(ctx, http.MethodGet, endpoint, nil, &payload)
	return payload.Jobs, err
}

func (c *Client) Job(ctx context.Context, jobID string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	err := c.request(ctx, http.MethodGet, path.Join("/v1/jobs", jobID), nil, &payload)
	return payload.Job, err
}

func (c *Client) JobEvents(ctx context.Context, jobID string, after int64, limit int) ([]microflowerproto.JobEvent, error) {
	if limit < 1 {
		limit = 300
	}
	if limit > 1000 {
		limit = 1000
	}
	var payload struct {
		Events []microflowerproto.JobEvent `json:"events"`
	}
	endpoint := path.Join("/v1/jobs", jobID, "events") + "?after=" + strconv.FormatInt(after, 10) + "&limit=" + strconv.Itoa(limit)
	err := c.request(ctx, http.MethodGet, endpoint, nil, &payload)
	return payload.Events, err
}

func (c *Client) CancelJob(ctx context.Context, jobID string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	err := c.request(ctx, http.MethodPost, path.Join("/v1/jobs", jobID, "cancel"), nil, &payload)
	return payload.Job, err
}

func (c *Client) Cleanup(ctx context.Context, knownImages []string) (microflowerproto.Job, error) {
	var payload struct {
		Job microflowerproto.Job `json:"job"`
	}
	err := c.request(ctx, http.MethodPost, "/v1/cleanup", microflowerproto.CleanupRequest{KnownImages: knownImages}, &payload)
	return payload.Job, err
}

type StackSummary struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Protected bool   `json:"protected"`
	Running   int    `json:"running"`
	Total     int    `json:"total"`
	Error     string `json:"error,omitempty"`
}

type StackDetail struct {
	StackSummary
	Compose string `json:"compose"`
}

type CaddyFile struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"read_only"`
	Content  string `json:"content"`
}

type CommandResult struct {
	Output string `json:"output,omitempty"`
}
type StacksResponse struct {
	Stacks   []StackSummary `json:"stacks"`
	AppsRoot string         `json:"apps_root"`
}
type StackResponse struct {
	Stack StackDetail `json:"stack"`
}
type CaddyFilesResponse struct {
	Files []CaddyFile `json:"files"`
	Root  string      `json:"root"`
}

func (c *Client) Stacks(ctx context.Context) (StacksResponse, error) {
	var value StacksResponse
	err := c.request(ctx, http.MethodGet, "/v1/infrastructure/stacks", nil, &value)
	return value, err
}
func (c *Client) Stack(ctx context.Context, id string) (StackDetail, error) {
	var value StackResponse
	err := c.request(ctx, http.MethodGet, "/v1/infrastructure/stacks/"+url.PathEscape(id), nil, &value)
	return value.Stack, err
}
func (c *Client) CreateStack(ctx context.Context, id, content string) (StackDetail, error) {
	var value StackResponse
	err := c.request(ctx, http.MethodPost, "/v1/infrastructure/stacks", map[string]string{"id": id, "content": content}, &value)
	return value.Stack, err
}
func (c *Client) SaveStackCompose(ctx context.Context, id, content string) (StackDetail, error) {
	var value StackResponse
	err := c.request(ctx, http.MethodPut, "/v1/infrastructure/stacks/"+url.PathEscape(id)+"/compose", map[string]string{"content": content}, &value)
	return value.Stack, err
}
func (c *Client) ApplyStack(ctx context.Context, id string) (CommandResult, error) {
	var value CommandResult
	err := c.request(ctx, http.MethodPost, "/v1/infrastructure/stacks/"+url.PathEscape(id)+"/apply", nil, &value)
	return value, err
}
func (c *Client) StopStack(ctx context.Context, id string) (CommandResult, error) {
	var value CommandResult
	err := c.request(ctx, http.MethodPost, "/v1/infrastructure/stacks/"+url.PathEscape(id)+"/stop", nil, &value)
	return value, err
}
func (c *Client) RestartStack(ctx context.Context, id string) (CommandResult, error) {
	var value CommandResult
	err := c.request(ctx, http.MethodPost, "/v1/infrastructure/stacks/"+url.PathEscape(id)+"/restart", nil, &value)
	return value, err
}
func (c *Client) StackLogs(ctx context.Context, id string, tail int) (string, error) {
	if tail < 1 {
		tail = 300
	}
	if tail > 2000 {
		tail = 2000
	}
	var value struct {
		Logs string `json:"logs"`
	}
	err := c.request(ctx, http.MethodGet, "/v1/infrastructure/stacks/"+url.PathEscape(id)+"/logs?tail="+strconv.Itoa(tail), nil, &value)
	return value.Logs, err
}
func (c *Client) CaddyFiles(ctx context.Context) (CaddyFilesResponse, error) {
	var value CaddyFilesResponse
	err := c.request(ctx, http.MethodGet, "/v1/infrastructure/caddy", nil, &value)
	return value, err
}
func (c *Client) SaveCaddyFile(ctx context.Context, id, content string) (CaddyFile, error) {
	var value struct {
		File CaddyFile `json:"file"`
	}
	err := c.request(ctx, http.MethodPut, "/v1/infrastructure/caddy", map[string]string{"id": id, "content": content}, &value)
	return value.File, err
}
func (c *Client) ReloadCaddy(ctx context.Context) (CommandResult, error) {
	var value CommandResult
	err := c.request(ctx, http.MethodPost, "/v1/infrastructure/caddy/reload", nil, &value)
	return value, err
}
