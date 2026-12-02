package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLimitedBuffer(t *testing.T) {
	b := limitedBuffer{limit: 3}
	if n, err := io.Copy(&b, io.LimitReader(strings.NewReader("abc"), 3)); n != 3 || err != nil || b.truncated {
		t.Fatalf("exact limit: n=%d, err=%v, truncated=%v", n, err, b.truncated)
	}
	if n, err := io.Copy(&b, io.LimitReader(strings.NewReader("def"), 3)); n != 3 || err != nil || !b.truncated || b.buf.String() != "abc" {
		t.Fatalf("limited copy: n=%d, err=%v, truncated=%v, output=%q", n, err, b.truncated, b.buf.String())
	}
}

func TestSandboxExecutionPolicy(t *testing.T) {
	runner := New(Config{MaxConcurrent: 1, MaxCodeBytes: 8})
	runner.dockerPath = "fixture-docker"
	for _, tc := range []struct {
		language string
		command  []string
	}{
		{"code_run_python", []string{runner.cfg.PythonImage, "python", "-c", "import sys; exec(sys.stdin.read())"}},
		{"code_run_bash", []string{runner.cfg.BashImage, "sh", "-s"}},
	} {
		args, err := runner.buildArgs(tc.language, "fixture-container")
		if err != nil || !reflect.DeepEqual(args[len(args)-len(tc.command):], tc.command) {
			t.Fatalf("language %s, args=%v, err=%v", tc.language, args, err)
		}
		for _, expected := range [][]string{
			{"--name", "fixture-container"}, {"--network", "none"}, {"--user", "65534:65534"},
			{"--cap-drop", "ALL"}, {"--security-opt", "no-new-privileges"}, {"--memory", "256m"},
			{"--cpus", "0.5"}, {"--pids-limit", "64"},
		} {
			if i := slices.Index(args, expected[0]); i < 0 || i+1 >= len(args) || args[i+1] != expected[1] {
				t.Fatalf("missing args %v: %v", expected, args)
			}
		}
		for _, expected := range []string{"--rm", "-i", "--read-only"} {
			if !slices.Contains(args, expected) {
				t.Fatalf("missing %s: %v", expected, args)
			}
		}
	}
	for _, tc := range []struct{ language, code string }{
		{"python", ""},
		{"python", strings.Repeat(" ", 9)},
		{"unsupported", "print(1)"},
	} {
		result, err := runner.Execute(context.Background(), tc.language, tc.code)
		if err == nil || result.ContainerName != "" || result.ExitCode != -1 || result.ExecutionID == "" {
			t.Fatalf("invalid execution: result=%+v err=%v", result, err)
		}
	}
	runner.semaphore <- struct{}{}
	defer func() { <-runner.semaphore }()
	if _, err := runner.Execute(context.Background(), "python", "print(1)"); !errors.Is(err, ErrCapacity) {
		t.Fatalf("occupied runner: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runner.Execute(ctx, "python", "print(1)"); !errors.Is(err, context.Canceled) {
		t.Fatalf("already canceled: %v", err)
	}
}

func TestSandboxExecuteWithLocalDocker(t *testing.T) {
	if os.Getenv("ASTERFLOW_G08_DOCKER_SMOKE") != "1" {
		t.Skip("opt-in local Docker execution")
	}
	runner := New(Config{MaxOutputBytes: 64})
	token := "local-fixture-runner-token"
	handler := NewHandler(runner, token)
	send := func(language, script string) ExecuteResponse {
		t.Helper()
		input, err := json.Marshal(ExecuteRequest{Language: language, Code: script})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, executionsPath, strings.NewReader(string(input)))
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var out ExecuteResponse
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || res.Code != http.StatusOK {
			t.Fatalf("unexpected HTTP response: %d, err=%v, body=%q", res.Code, err, res.Body.String())
		}
		return out
	}
	ok := send("python", "print(6 * 7)")
	if ok.Error != "" || ok.Result.Stdout != "42\n" || ok.Result.ExitCode != 0 || ok.Result.OutputTruncated {
		t.Fatalf("Python: %+v", ok)
	}
	bash := send("bash", "printf 'ok\\n'")
	if bash.Error != "" || bash.Result.Stdout != "ok\n" || bash.Result.ExitCode != 0 {
		t.Fatalf("Bash: %+v", bash)
	}
	failed := send("python", "import sys; print('before'); sys.stderr.write('fixture'); sys.exit(2)")
	if failed.Error == "" || failed.Result.Stdout != "before\n" || failed.Result.Stderr != "fixture" || failed.Result.ExitCode != 2 {
		t.Fatalf("exit result: %+v", failed)
	}
	big := send("python", "import sys; print('a' * 200); sys.stderr.write('b' * 200)")
	if big.Error != "" || len(big.Result.Stdout) != 64 || len(big.Result.Stderr) != 64 || !big.Result.OutputTruncated {
		t.Fatalf("bounded output: %+v", big)
	}
	slow := New(Config{Timeout: 2 * time.Second})
	result, err := slow.Execute(context.Background(), "python", "import time; time.sleep(20)")
	if err == nil || !result.TimedOut || result.ContainerName == "" || len(slow.semaphore) != 0 {
		t.Fatalf("timeout: result=%+v, err=%v, slots=%d", result, err, len(slow.semaphore))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, slow.dockerPath, "container", "ls", "--all",
		"--filter", "name=^/"+result.ContainerName+"$", "--format", "{{.Names}}").CombinedOutput()
	if err != nil || len(strings.TrimSpace(string(out))) != 0 {
		t.Fatalf("timed-out container still present or list failed: output=%q, err=%v", out, err)
	}
	t.Logf("Python=%q, Bash=%q, exit=%d, stdout/stderr limits=%d/%d, timeout cleanup passed",
		ok.Result.Stdout, bash.Result.Stdout, failed.Result.ExitCode, len(big.Result.Stdout), len(big.Result.Stderr))
}
