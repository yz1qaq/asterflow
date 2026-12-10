package sandbox_test

import (
	"context"
	"encoding/json"
	"github.com/yz1qaq/asterflow/internal/platform"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
	"github.com/yz1qaq/asterflow/internal/runtime/sandbox"
	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientCodeToolBinding(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(sandbox.ExecuteResponse{Result: sandbox.Result{ExecutionID: "exec-fixture", Stdout: "42\n", DurationMS: 9}})
	}))
	defer server.Close()
	client, err := sandbox.NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	service := tool.NewService(platform.NewMemoryToolStore())
	registry := tooling.NewRegistry(service, client)
	for _, tc := range []struct {
		name   string
		stored map[string]any
	}{
		{name: "empty", stored: map[string]any{}},
		{name: "legacy", stored: map[string]any{"required": []string{"legacy"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := json.Marshal(tc.stored)
			if err != nil {
				t.Fatal(err)
			}
			meta, err := service.CreateTool(ctx, tool.CreateToolRequest{WorkspaceID: "w1", Name: "run_python_" + tc.name, SourceType: "code_execution", SchemaJSON: string(schema), EndpointConfig: `{"language":"python"}`, CreatedBy: "u1"})
			if err != nil {
				t.Fatal(err)
			}
			bt, err := registry.Build(ctx, meta.ID)
			if err != nil {
				t.Fatal(err)
			}
			built := bt.Tool
			info, err := built.Info(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if info.ParamsOneOf == nil {
				t.Fatal("Eino tool declaration is missing the required code schema")
			}
			spec, err := info.ParamsOneOf.ToJSONSchema()
			if err != nil {
				t.Fatal(err)
			}
			// 此包以 Extras 保存完整的 JSON Schema，用实际发布给模型的 JSON 检查两层字段。
			raw, err := json.Marshal(spec)
			if err != nil {
				t.Fatal(err)
			}
			var decl struct {
				Required   []string
				Properties map[string]struct{ Type string }
			}
			if err := json.Unmarshal(raw, &decl); err != nil {
				t.Fatal(err)
			}
			if len(decl.Required) != 1 || decl.Required[0] != "code" || decl.Properties["code"].Type != "string" {
				t.Fatalf("tool parameters = %s", raw)
			}

			calls := 0
			runCtx := tooling.WithSandboxObserver(ctx, func(result tooling.SandboxResult, err error) error {
				calls++
				if err != nil || result.Language != "python" || result.ExecutionID != "exec-fixture" || result.DurationMS != 9 {
					t.Fatalf("observed %+v, %v", result, err)
				}
				return nil
			})
			if _, err := built.InvokableRun(runCtx, `{}`); err == nil || calls != 0 {
				t.Fatal("missing code reached runner")
			}
			out, err := built.InvokableRun(runCtx, `{"code":"print(42)"}`)
			if err != nil || out != "42\n" || calls != 1 {
				t.Fatalf("output = %q, calls = %d, err = %v", out, calls, err)
			}
		})
	}
}
