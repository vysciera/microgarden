package runtimeagent

import (
	"strings"
	"testing"

	"microgarden/internal/agentproto"
)

func TestManagementWildcardRedirect(t *testing.T) {
	rendered := renderCaddyfile("/run/caddy-admin/admin.sock", "apps.example.test", "app:8080", nil, map[string]agentproto.RuntimeStatus{})
	if !strings.Contains(rendered, "*.apps.example.test") || !strings.Contains(rendered, "redir https://apps.example.test/ 308") {
		t.Fatalf("management wildcard redirect missing: %s", rendered)
	}
}
