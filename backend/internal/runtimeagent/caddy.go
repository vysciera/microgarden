package runtimeagent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"microgarden/internal/agentproto"
)

type caddyClient struct {
	socket string
	http   *http.Client
}

func newCaddyClient(socket string) *caddyClient {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
	return &caddyClient{socket: socket, http: &http.Client{Transport: transport, Timeout: 20 * time.Second}}
}

func (c *caddyClient) loadCaddyfile(ctx context.Context, contents string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://caddy/load", strings.NewReader(contents))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/caddyfile")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("caddy admin API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("caddy rejected configuration: %s", strings.TrimSpace(string(data)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

func renderCaddyfile(adminSocket, siteAddress, managementUpstream string, specs []agentproto.ApplicationSpec, statuses map[string]agentproto.RuntimeStatus) string {
	var buffer bytes.Buffer
	fmt.Fprintf(&buffer, "{\n\tadmin unix/%s|0660\n}\n\n", adminSocket)
	fmt.Fprintf(&buffer, "%s {\n", siteAddress)
	buffer.WriteString("\tencode zstd gzip\n")
	buffer.WriteString("\theader {\n\t\t-Server\n\t\tX-Content-Type-Options \"nosniff\"\n\t\tReferrer-Policy \"no-referrer\"\n\t\tPermissions-Policy \"camera=(), microphone=(), geolocation=()\"\n\t\tStrict-Transport-Security \"max-age=31536000\"\n\t}\n")
	buffer.WriteString("\tlog {\n\t\toutput file /data/access.log {\n\t\t\tmode 0600\n\t\t\troll_size 10MiB\n\t\t\troll_keep 5\n\t\t\troll_keep_for 168h\n\t\t}\n\t\tformat json\n\t}\n")
	fmt.Fprintf(&buffer, "\treverse_proxy %s {\n\t\thealth_uri /api/healthz\n\t\thealth_interval 30s\n\t\thealth_timeout 5s\n\t}\n}\n\n", managementUpstream)
	fmt.Fprintf(&buffer, "*.%s {\n\tredir https://%s/ 308\n}\n\n", siteAddress, siteAddress)

	type route struct {
		host string
		app  agentproto.ApplicationSpec
	}
	var routes []route
	for _, spec := range specs {
		for _, domain := range spec.Domains {
			if domain.Enabled {
				routes = append(routes, route{host: domain.Hostname, app: spec})
			}
		}
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].host < routes[j].host })
	for _, item := range routes {
		status := statuses[item.app.ID]
		fmt.Fprintf(&buffer, "%s {\n", item.host)
		buffer.WriteString("\tencode zstd gzip\n")
		buffer.WriteString("\theader {\n\t\t-Server\n\t\tX-Content-Type-Options \"nosniff\"\n\t\tReferrer-Policy \"strict-origin-when-cross-origin\"\n\t\tStrict-Transport-Security \"max-age=31536000\"\n\t}\n")
		switch {
		case item.app.Visibility == "private":
			buffer.WriteString("\trespond \"not found\" 404\n")
		case item.app.DesiredState == "running" && status.State == "running" && status.Health != "unhealthy":
			fmt.Fprintf(&buffer, "\treverse_proxy %s:8080\n", containerName(item.app.ID))
		default:
			buffer.WriteString("\trespond \"application unavailable\" 503\n")
		}
		buffer.WriteString("}\n\n")
	}
	return buffer.String()
}
