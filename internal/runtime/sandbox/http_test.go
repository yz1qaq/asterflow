package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type backendStub struct {
	calls      int
	language   string
	code       string
	result     Result
	executeErr error
	checkErr   error
	ctxErr     error
}

func (b *backendStub) Execute(ctx context.Context, language, code string) (Result, error) {
	b.calls++
	b.language, b.code, b.ctxErr = language, code, ctx.Err()
	return b.result, b.executeErr
}

func (b *backendStub) Check(context.Context) error { return b.checkErr }

func TestRunnerHTTP(t *testing.T) {
	const token = "fixture-only-runner-token"
	const input = `{"language":"python","code":"print(6 * 7)"}`
	backend := &backendStub{result: Result{ExecutionID: "fixture-1", Stdout: "42\n", ExitCode: 0}}
	handler := NewHandler(backend, token)
	send := func(method, path, authorization, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", authorization)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if response := send(http.MethodGet, "/healthz", "", ""); response.Code != http.StatusOK {
		t.Fatalf("health returned %d", response.Code)
	}
	for _, tc := range []struct {
		name, method, authorization, body string
		want                              int
	}{
		{"wrong method", http.MethodGet, "Bearer " + token, input, http.StatusMethodNotAllowed},
		{"missing token", http.MethodPost, "", input, http.StatusUnauthorized},
		{"wrong token", http.MethodPost, "Bearer another-token", input, http.StatusUnauthorized},
		{"null request", http.MethodPost, "Bearer " + token, "null", http.StatusBadRequest},
		{"unknown field", http.MethodPost, "Bearer " + token, `{"code":"print(42)","extra":true}`, http.StatusBadRequest},
		{"two objects", http.MethodPost, "Bearer " + token, input + "{}", http.StatusBadRequest},
		{"too large", http.MethodPost, "Bearer " + token, input + strings.Repeat(" ", maxRequestBytes), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := send(tc.method, executionsPath, tc.authorization, tc.body)
			if response.Code != tc.want || backend.calls != 0 {
				t.Fatalf("status=%d, backend calls=%d, want status=%d and no execution", response.Code, backend.calls, tc.want)
			}
		})
	}

	if response := send(http.MethodGet, "/readyz", "", ""); response.Code != http.StatusOK {
		t.Fatalf("ready returned %d", response.Code)
	}
	backend.checkErr = errors.New("fixture image unavailable")
	if response := send(http.MethodGet, "/readyz", "", ""); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable readiness returned %d", response.Code)
	}

	checkExecution := func(wantStatus int, wantError string) {
		t.Helper()
		response := send(http.MethodPost, executionsPath, "Bearer "+token, input)
		var got ExecuteResponse
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil ||
			response.Code != wantStatus || got.Result != backend.result || got.Error != wantError {
			t.Fatalf("status=%d response=%+v err=%v", response.Code, got, err)
		}
	}
	checkExecution(http.StatusOK, "")
	if backend.calls != 1 || backend.language != "python" || backend.code != "print(6 * 7)" {
		t.Fatalf("wrong handoff: %+v", backend)
	}
	backend.result = Result{ExecutionID: "fixture-2", Stderr: "invalid expression", ExitCode: 1}
	backend.executeErr = errors.New("execution failed")
	checkExecution(http.StatusOK, "execution failed")

	backend.result = Result{}
	backend.executeErr = fmt.Errorf("fixture: %w", ErrCapacity)
	checkExecution(http.StatusTooManyRequests, backend.executeErr.Error())

	request := httptest.NewRequest(http.MethodPost, executionsPath, strings.NewReader(input))
	request.Header.Set("Authorization", "Bearer "+token)
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	handler.ServeHTTP(httptest.NewRecorder(), request.WithContext(ctx))
	if !errors.Is(backend.ctxErr, context.Canceled) {
		t.Fatalf("execution backend lost request cancellation: %v", backend.ctxErr)
	}
}
