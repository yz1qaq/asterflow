# G08 首批教学任务：Runner 执行协议和 HTTP Handler

状态：固定 Final 的真实 Docker 层已用本机回环 HTTP 验证。AsterFlow 的 `result.go` 与 `http.go` 已由负责人保存，同包 HTTP 回归已合入，正式工作区使用替身后端通过 Go race 和 vet。

## 本批范围

- 在 `internal/runtime/sandbox/result.go` 定义执行结果和容量错误。
- 在 `internal/runtime/sandbox/http.go` 实现与 Final 一致的探针和执行入口。`POST /v1/executions` 校验服务令牌、限制请求体大小、读取一个 JSON 对象并把请求 context 交给实际后端。
- `/healthz` 只表明进程在线，`/readyz` 调用执行后端的 `Check`。执行出错时结构化结果与错误能够同时返回，容量不足单独对应 HTTP 429。
- Runner 是独立进程，按 Final 使用标准库 HTTP。平台管理和对外 API 仍用 Gin。此批先定义执行入口，Docker 后端、平台 Client 和正式进程装配按后续步骤接入。
- 小修正：字面值 `null` 在 Handler 层作为无效请求拒绝，解码失败返回固定文案。

固定 Final 在 `baed6c3` 使用原 Runner Handler 和后端，临时环回监听，执行 `print(6 * 7)` 返回 `stdout="42\n"`、`exit_code=0`、`timed_out=false`、`output_truncated=false`。

## 候选代码

### `internal/runtime/sandbox/result.go`

```go
package sandbox

import "errors"

// ErrCapacity 表示所有执行槽位都已占用，请求没有开始执行。
var ErrCapacity = errors.New("sandbox: runner capacity exhausted")

// Result 是一次沙箱执行返回的结构化结果。
type Result struct {
    ExecutionID     string `json:"execution_id"`
    ContainerName   string `json:"container_name"`
    Stdout          string `json:"stdout"`
    Stderr          string `json:"stderr"`
    ExitCode        int    `json:"exit_code"`
    DurationMS      int64  `json:"duration_ms"`
    TimedOut        bool   `json:"timed_out"`
    OutputTruncated bool   `json:"output_truncated"`
}
```

### `internal/runtime/sandbox/http.go`

```go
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
```

## 验收

候选覆盖：GET 健康与就绪探针、错误 HTTP 方法、缺少或错误令牌、空对象值、未知字段、附加 JSON、超限请求、成功结果、保留脚本错误的结果、容量不足以及 HTTP context 传给后端。通过 `go test -race -count=1 ./internal/runtime/sandbox` 和 `go vet ./internal/runtime/sandbox`。正式工作区已保存同包 `http_test.go` 并通过复验。接续[Docker 配置与就绪检查](G08-docker-readiness.md)。
