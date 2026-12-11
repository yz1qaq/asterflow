package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
)

func TestA2ARegistrySendMessage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /card", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture") != "value" {
			http.Error(w, "missing auth", 401)
			return
		}
		fmt.Fprintf(w, `{"supportedInterfaces":[{"url":"ignored","protocolBinding":"HTTP+JSON"},{"url":"http://%s/send","protocolBinding":"JSONRPC","protocolVersion":"1.0","tenant":"shop"},{"url":"ignored","protocolBinding":"JSONRPC"}]}`, r.Host)
	})
	mux.HandleFunc("POST /send", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture") != "value" || r.Header.Get("A2A-Version") != "1.0" {
			http.Error(w, "missing headers", 400)
			return
		}
		var req struct {
			ID              int
			JSONRPC, Method string
			Params          struct {
				Tenant  string
				Message struct {
					Role, MessageID string
					Parts           []struct{ Text string }
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		msg := req.Params.Message
		if req.ID != 1 || req.JSONRPC != "2.0" || req.Method != "SendMessage" || req.Params.Tenant != "shop" || msg.Role != "ROLE_USER" || len(msg.Parts) != 1 || msg.Parts[0].Text != "查询 A2A-1001" {
			t.Errorf("unexpected request: %+v", req)
		}
		if _, err := uuid.Parse(msg.MessageID); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"id":1,"jsonrpc":"2.0","result":{"message":{"parts":[{"text":"已发货"}]}}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	registry, err := NewRegistry(tool.NewEndpointPolicy([]string{"127.0.0.1"}, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"card_url", "url"} {
		target := &tool.ExecutionConfig{Tool: &domain.Tool{ID: "logistics"}, VersionID: "v1", Config: &tool.ToolConfig{SourceType: "a2a", EndpointConfig: map[string]any{key: srv.URL + "/card"}, Schema: map[string]any{"type": "object"}, AuthConfig: map[string]any{"header": "X-Fixture", "value": "value"}}}
		built, err := registry.Build(target)
		if err != nil {
			t.Fatal(err)
		}
		out, err := built.Executor.Execute(t.Context(), json.RawMessage(`{"message":"查询 A2A-1001"}`))
		if err != nil || out != `{"message":{"parts":[{"text":"已发货"}]}}` {
			t.Fatalf("%s: %q, %v", key, out, err)
		}
	}
}

func TestA2AFullMessage(t *testing.T) {
	input := json.RawMessage(`{"message":{"messageId":"fixed","taskId":"task1","parts":[{"text":"继续"}]},"metadata":{"n":9007199254740993},"configuration":{"returnImmediately":true}}`)
	params, err := buildSendMessageParams(input, "tenant")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"messageId":"fixed"`, `"taskId":"task1"`, `"role":"ROLE_USER"`, "9007199254740993", `"returnImmediately":true`, `"tenant":"tenant"`} {
		if !strings.Contains(string(raw), field) {
			t.Fatalf("lost %s in %s", field, raw)
		}
	}
}

func TestA2AFailures(t *testing.T) {
	for _, tc := range []struct{ name, card, reply, want string }{
		{"no JSONRPC", `{"supportedInterfaces":[]}`, "", "no A2A JSONRPC"},
		{"other origin", `{"supportedInterfaces":[{"url":"https://example.invalid/agent","protocolBinding":"JSONRPC"}]}`, "", "same origin"},
		{"rpc error", "", `{"id":1,"jsonrpc":"2.0","error":{"code":-32602,"message":"bad input"}}`, "-32602"},
		{"missing result", "", `{"id":1,"jsonrpc":"2.0"}`, "missing A2A"},
		{"wrong id", "", `{"id":2,"jsonrpc":"2.0","result":{}}`, "response version or id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/card" {
					if tc.card != "" {
						fmt.Fprint(w, tc.card)
						return
					}
					fmt.Fprintf(w, `{"supportedInterfaces":[{"url":"http://%s/rpc","protocolBinding":"JSONRPC"}]}`, r.Host)
					return
				}
				fmt.Fprint(w, tc.reply)
			}))
			defer srv.Close()
			e := a2aExecutor{cardURL: srv.URL + "/card", client: srv.Client()}
			if _, err := e.Execute(t.Context(), json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestA2ACancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/card" {
			fmt.Fprintf(w, `{"supportedInterfaces":[{"url":"http://%s/rpc","protocolBinding":"JSONRPC"}]}`, r.Host)
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		cancel()
		<-r.Context().Done()
		close(stopped)
	}))
	defer srv.Close()
	e := a2aExecutor{cardURL: srv.URL + "/card", client: srv.Client()}
	if _, err := e.Execute(ctx, json.RawMessage(`{"message":"hi"}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("remote request still active")
	}
}
