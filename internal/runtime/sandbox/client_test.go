package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

type fakeBackend struct {
	result Result
	err    error
	ready  error
}

func (f fakeBackend) Execute(_ context.Context, language, code string) (Result, error) {
	if language != "python" || code != "print(42)" {
		return Result{}, errors.New("unexpected input")
	}
	return f.result, f.err
}

func (f fakeBackend) Check(context.Context) error { return f.ready }

func TestHTTPClientExecute(t *testing.T) {
	server := httptest.NewServer(NewHandler(fakeBackend{result: Result{
		ExecutionID: "exec-1", Stdout: "42\n", ExitCode: 0,
	}}, "test-token"))
	defer server.Close()

	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	output, err := client.Run(context.Background(), "python", "print(42)")
	if err != nil {
		t.Fatal(err)
	}
	if output != "42\n" {
		t.Fatalf("output = %q", output)
	}
	if err := client.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestHTTPClientRejectsWrongToken(t *testing.T) {
	server := httptest.NewServer(NewHandler(fakeBackend{}, "test-token"))
	defer server.Close()
	client, err := NewClient(server.URL, "wrong-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(context.Background(), "python", "print(42)"); err == nil {
		t.Fatal("expected unauthorized error")
	}
}

func TestHTTPClientPreservesExecutionError(t *testing.T) {
	want := Result{ExecutionID: "exec-2", Stderr: "boom", ExitCode: 1}
	server := httptest.NewServer(NewHandler(fakeBackend{result: want, err: errors.New("execution failed")}, "test-token"))
	defer server.Close()
	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Execute(context.Background(), "python", "print(42)")
	if err == nil || err.Error() != "execution failed" {
		t.Fatalf("err = %v", err)
	}
	if got.ExecutionID != want.ExecutionID || got.ExitCode != want.ExitCode || got.Stderr != want.Stderr {
		t.Fatalf("result = %#v", got)
	}
}

func TestClientRejectsRedirectAndOversizedReply(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect unexpectedly followed")
	}))
	defer destination.Close()
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		message string
	}{
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
		}, "307"},
		{"oversize", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat(" ", maxResponseBytes+1)))
		}, "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			client, err := NewClient(server.URL, "fixture-token")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Execute(context.Background(), "python", "print(42)"); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("want %q, got %v", tc.message, err)
			}
		})
	}
}

func TestClientToDocker(t *testing.T) {
	if os.Getenv("ASTERFLOW_G08_DOCKER_SMOKE") != "1" {
		t.Skip("requires local Docker")
	}
	server := httptest.NewServer(NewHandler(New(DefaultConfig()), "fixture-token"))
	defer server.Close()
	client, err := NewClient(server.URL, "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := client.Execute(context.Background(), "python", "print(6 * 7)")
	if err != nil || res.Stdout != "42\n" || res.ExitCode != 0 || res.ExecutionID == "" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestClientCodeToolBinding(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(NewHandler(fakeBackend{result: Result{
		ExecutionID: "exec-fixture", Stdout: "42\n", DurationMS: 9,
	}}, "test-token"))
	defer server.Close()

	client, err := NewClient(server.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := tooling.NewRegistry(tool.NewEndpointPolicy(nil, false))
	if err != nil {
		t.Fatal(err)
	}
	registry.ConfigureSandbox(client)

	for _, tc := range []struct {
		name   string
		stored map[string]any
	}{
		{name: "empty"},
		{name: "legacy", stored: map[string]any{"required": []string{"legacy"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			built, err := registry.BuildInvokable(&tool.ExecutionConfig{
				Tool:   &domain.Tool{Name: "run_python"},
				Config: &tool.ToolConfig{SourceType: "code_execution", Schema: tc.stored},
			})
			if err != nil {
				t.Fatal(err)
			}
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
