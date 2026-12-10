package sandbox

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
)

const (
	executionsPath  = "/v1/executions"
	maxRequestBytes = 128 << 10
)

type ExecuteRequest struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

type ExecuteResponse struct {
	Result Result `json:"result"`
	Error  string `json:"error,omitempty"`
}

type executionBackend interface {
	Execute(ctx context.Context, language, code string) (Result, error)
	Check(ctx context.Context) error
}

type Handler struct {
	backend executionBackend
	token   string
}

func NewHandler(backend executionBackend, token string) http.Handler {
	h := &Handler{backend: backend, token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.health)
	mux.HandleFunc("/readyz", h.ready)
	mux.HandleFunc(executionsPath, h.execute)
	return mux
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// 进程活着时，Docker 或镜像也可能还没准备好。
	if err := h.backend.Check(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (h *Handler) execute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// 只接受带 Runner 服务令牌的请求，通过后才读取代码。
	if h.token == "" || !validBearerToken(r.Header.Get("Authorization"), h.token) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request *ExecuteRequest
	if err := decoder.Decode(&request); err != nil || request == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid execution request"})
		return
	}
	//确保请求体结束
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request must contain one JSON object"})
		return
	}

	// 把 HTTP 请求的取消信号继续传给执行后端。
	result, err := h.backend.Execute(r.Context(), request.Language, request.Code)
	log.Printf("sandbox execution id=%s language=%q exit_code=%d duration_ms=%d timed_out=%t truncated=%t error=%t",
		result.ExecutionID, request.Language, result.ExitCode, result.DurationMS, result.TimedOut, result.OutputTruncated, err != nil)

	response := ExecuteResponse{Result: result}
	if err != nil {
		response.Error = err.Error()
	}
	status := http.StatusOK
	if errors.Is(err, ErrCapacity) {
		status = http.StatusTooManyRequests
	}
	writeJSON(w, status, response)
}

func validBearerToken(header, token string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
