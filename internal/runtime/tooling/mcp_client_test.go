package tooling

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
)

func TestMCPStreamableHTTPExecutorJSON(t *testing.T) {
	const sessionID = "session-123"
	var initialized, called, deleted atomic.Bool
	var requests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method == http.MethodDelete {
			if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("MCP-Session-ID") != sessionID {
				http.Error(w, "invalid close request", 401)
				return
			}
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-Tenant") != "test" {
			http.Error(w, "missing auth headers", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "initialize":
			w.Header().Set("MCP-Session-Id", sessionID)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}}`, req.ID)
		case "notifications/initialized":
			if r.Header.Get("MCP-Session-Id") != sessionID || r.Header.Get("MCP-Protocol-Version") != "2025-11-25" {
				http.Error(w, "missing session headers", http.StatusBadRequest)
				return
			}
			initialized.Store(true)
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"other","inputSchema":{"type":"object"}},{"name":"weather","description":"weather","inputSchema":{"type":"object","properties":{"city":{"type":"string"}}}}]}}`, req.ID)
		case "tools/call":
			args, _ := req.Params["arguments"].(map[string]any)
			if req.Params["name"] != "weather" || args["city"] != "beijing" {
				http.Error(w, "wrong tool", http.StatusBadRequest)
				return
			}
			called.Store(true)
			if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
				http.Error(w, "missing accept", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"sunny"}],"structuredContent":{"temp":22},"isError":false}}`, req.ID)
		default:
			http.Error(w, "unknown method", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	registry, err := NewRegistry(tool.NewEndpointPolicy([]string{"127.0.0.1"}, false))
	if err != nil {
		t.Fatal(err)
	}
	built, err := registry.Build(&tool.ExecutionConfig{
		Tool: &domain.Tool{ID: "weather-tool"}, VersionID: "v1",
		Config: &tool.ToolConfig{
			SourceType: "mcp_server",
			EndpointConfig: map[string]any{
				"url": srv.URL, "tool_name": "weather", "transport": "streamable_http",
			},
			AuthConfig: map[string]any{
				"header": "Authorization", "value": "Bearer fixture",
				"headers": map[string]any{"X-Tenant": "test"},
			},
			Schema: map[string]any{
				"type": "object", "required": []string{"city"},
				"properties": map[string]any{"city": map[string]any{"type": "string"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := built.Executor.Execute(t.Context(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("missing city passed schema validation")
	}
	if requests.Load() != 0 {
		t.Fatalf("tool server received %d request(s) before valid input", requests.Load())
	}
	out, err := built.Executor.Execute(t.Context(), json.RawMessage(`{"city":"beijing"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !initialized.Load() || !called.Load() || !deleted.Load() {
		t.Fatalf("lifecycle incomplete: initialized=%v called=%v deleted=%v", initialized.Load(), called.Load(), deleted.Load())
	}
	if !strings.Contains(out, "sunny") || !strings.Contains(out, `"temp":22`) {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestMCPStreamableHTTPExecutorSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo","description":"echo","inputSchema":{"type":"object"}}]}}`, req.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message\n")
			fmt.Fprintf(w, `data: {"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"from sse"}]}}`+"\n\n", req.ID)
		}
	}))
	defer srv.Close()

	exec := &mcpExecutor{client: srv.Client(), config: tool.MCPConfig{URL: srv.URL, ToolName: "echo"}}
	out, err := exec.Execute(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if out != "from sse" {
		t.Fatalf("unexpected output %q", out)
	}
}

// Only the regression launches this fixed helper. Platform endpoints cannot select a command.
func TestMCPStdioHelper(t *testing.T) {
	if os.Getenv("ASTERFLOW_TEST_MCP_CHILD") != "1" {
		return
	}
	s := server.NewMCPServer("fixture", "1", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool("get_order"), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := req.RequireString("order_id")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText("order " + id), nil
	})
	if err := server.NewStdioServer(s).Listen(context.Background(), os.Stdin, os.Stdout); err != nil && err != io.EOF {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestMCPStdioCallReapsChild(t *testing.T) {
	var child *exec.Cmd
	// Only allow this test binary and this specific test case.
	stdio := transport.NewStdioWithOptions(os.Args[0], nil, nil, transport.WithCommandFunc(
		func(ctx context.Context, _ string, _, _ []string) (*exec.Cmd, error) {
			child = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPStdioHelper$")
			child.Env = append(os.Environ(), "ASTERFLOW_TEST_MCP_CHILD=1")
			return child, nil
		}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	e := mcpExecutor{config: tool.MCPConfig{ToolName: "get_order"}}
	result, err := e.runClient(ctx, client.NewClient(stdio), json.RawMessage(`{"order_id":"MCP-1001"}`))
	if err != nil || result != "order MCP-1001" {
		t.Fatalf("result %q: %v", result, err)
	}
	if child.ProcessState == nil || !child.ProcessState.Success() {
		t.Fatalf("child not reaped successfully: %v", child.ProcessState)
	}
}

func TestMCPCloseAfterInterruptedCall(t *testing.T) {
	for _, mode := range []string{"cancel", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			s := server.NewMCPServer("fixture", "1", server.WithToolCapabilities(false))
			s.AddTool(mcp.NewTool("get_order"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return mcp.NewToolResultText("unused"), nil
			})
			h := server.NewStreamableHTTPServer(s)
			defer h.Shutdown(context.Background())
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var closed, reached atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					closed.Store(r.Header.Get("Mcp-Session-Id") != "")
					h.ServeHTTP(w, r)
					return
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(raw))
				var rpc struct{ Method string }
				_ = json.Unmarshal(raw, &rpc)
				if rpc.Method == "tools/call" {
					reached.Store(true)
					if mode == "cancel" {
						cancel()
						<-r.Context().Done()
						return
					}
					panic(http.ErrAbortHandler) // Close the connection without a JSON-RPC response.
				}
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()
			e := mcpExecutor{config: tool.MCPConfig{URL: srv.URL, ToolName: "get_order"}, client: srv.Client()}
			if _, err := e.Execute(ctx, json.RawMessage(`{}`)); err == nil || !reached.Load() || !closed.Load() {
				t.Fatalf("error=%v reached=%v closed=%v", err, reached.Load(), closed.Load())
			}
		})
	}
}
