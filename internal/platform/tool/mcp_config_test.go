package tool

import (
	"strings"
	"testing"
)

func TestMCPEndpointConfig(t *testing.T) {
	const publicURL = "https://93.184.216.34/mcp"
	policy := NewEndpointPolicy(nil, false)
	for _, tc := range []struct {
		name     string
		endpoint map[string]any
		want     string
	}{
		{"streamable HTTP", map[string]any{"transport": "streamable_http", "url": publicURL, "tool_name": "get_order", "protocol_version": "2025-11-25"}, ""},
		{"URL defaults to HTTP", map[string]any{"url": publicURL, "tool_name": "get_order"}, ""},
		{"http alias", map[string]any{"transport": "http", "url": publicURL, "tool_name": "get_order"}, ""},
		{"missing tool name", map[string]any{"url": publicURL}, "tool_name"},
		{"empty tool name", map[string]any{"url": publicURL, "tool_name": "  "}, "tool_name"},
		{"missing URL", map[string]any{"transport": "streamable_http", "tool_name": "get_order"}, "url"},
		{"invalid transport type", map[string]any{"transport": false, "url": publicURL, "tool_name": "get_order"}, "transport"},
		{"invalid protocol field", map[string]any{"url": publicURL, "tool_name": "get_order", "protocol_version": 42}, "protocol_version"},
		{"unsupported transport", map[string]any{"transport": "sse", "url": publicURL, "tool_name": "get_order"}, "transport"},
		{"stdio stays disabled", map[string]any{"transport": "stdio", "url": publicURL, "tool_name": "get_order"}, "stdio is disabled"},
		{"private address", map[string]any{"url": "http://127.0.0.1:8080/mcp", "tool_name": "get_order"}, "private or local"},
		{"query on public config", map[string]any{"url": publicURL + "?fixture=1", "tool_name": "get_order"}, "query or fragment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := policy.validateConfig(t.Context(), "mcp_server", tc.endpoint)
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}
