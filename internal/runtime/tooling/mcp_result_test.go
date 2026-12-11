package tooling

import (
	"encoding/json"
	"testing"
)

func TestFormatMCPToolResult(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
		wantErr         bool
	}{
		{"text and structured", `{"content":[{"type":"text","text":"first"},{"type":"text","text":"second"}],"structuredContent":{"count":2}}`, "first\nsecond\n" + `{"count":2}`, false},
		{"structured only", `{"content":[],"structuredContent":{"sku":"abc"}}`, `{"sku":"abc"}`, false},
		{"fallback", `{"content":[{"type":"image","data":"abc"}],"structuredContent":null}`, `{"content":[{"type":"image","data":"abc"}],"structuredContent":null}`, false},
		{"tool error", `{"content":[{"type":"text","text":"order missing"}],"isError":true}`, "mcp tool error: order missing", true},
		{"invalid JSON", `{`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := formatMCPToolResult(json.RawMessage(tc.raw))
			if tc.wantErr {
				if got != "" || err == nil || (tc.want != "" && err.Error() != tc.want) {
					t.Fatalf("got %q, %v", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}
