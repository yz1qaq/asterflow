package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type basicAdapterRunner struct{ calls int }

func (r *basicAdapterRunner) Run(_ context.Context, lang, code string) (string, error) {
	r.calls++
	if lang != "python" || code != "print(42)" {
		return "", errors.New("wrong input")
	}
	return "42\n", nil
}

type detailAdapterRunner struct {
	basicAdapterRunner
	failure error
}

func (r *detailAdapterRunner) RunDetailed(context.Context, string, string) (SandboxResult, error) {
	return SandboxResult{ExecutionID: "id", Stdout: "before", ExitCode: 1}, r.failure
}
func TestG08Adapter(t *testing.T) {
	ctx := context.Background()
	r := new(basicAdapterRunner)
	ex := newSandboxExecutor(r, "python")
	in := json.RawMessage(`{"code":"print(42)"}`)
	if out, err := ex.Execute(ctx, in); out != "42\n" || err != nil {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := ex.Execute(ctx, json.RawMessage(`{}`)); err == nil || r.calls != 1 {
		t.Fatal("missing code reached runner")
	}
	runErr, auditErr := errors.New("run"), errors.New("audit")
	d := &detailAdapterRunner{failure: runErr}
	calls := 0
	ctx = WithSandboxObserver(ctx, func(result SandboxResult, err error) error {
		calls++
		if result.ExecutionID != "id" || result.ExitCode != 1 || err != runErr {
			t.Fatal("missing result")
		}
		return auditErr
	})
	out, err := newSandboxExecutor(d, "python").Execute(ctx, in)
	if calls != 1 || d.calls != 0 || out != "before" || !errors.Is(err, runErr) || !errors.Is(err, auditErr) {
		t.Fatalf("%q %v", out, err)
	}
}
