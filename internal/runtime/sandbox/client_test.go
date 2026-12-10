package sandbox

import (
	"context"

	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
