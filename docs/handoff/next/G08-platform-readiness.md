# G08 平台就绪探针

更新于 2026-12-02。以下三处生产改动已保存，正式进程通过 Runner 未启动时就绪为 503、启动后为 200 的验证。路由回归已归入既有 TestReadiness，进程回归用隔离 PostgreSQL、Redis 和回环 Runner 夹具。

修复 Load 成功返回未携带 Runner 配置的遗漏，将探针接在正式 server 的同一份 Client 上。固定 Final 按 PostgreSQL、Redis、Runner 顺序检查，本项目沿用 Gin 的既有两秒总超时和对外纯文本协议。

生产代码由学员保存。正式源码已通过空 Schema 的 Eino 回归，新增配置用例可复现零值。包含下列生产改动和测试的临时候选通过 config、api、cmd/server、runtime/sandbox 四包 race（无外部 PG，Runner 探针为回环 HTTP 夹具）。当学员保存后补入候选就绪探针和进程级测试，正式测试 PostgreSQL/Redis 需隔离实例。

## 工具管理桌面验收

管理端已接入代码执行工具注册、语言选择、试跑编辑器、结果和版本管理。93 项前端测试和生产构建通过。在独立 PostgreSQL、Redis 和 Docker Runner 上用 Chrome 验证 Python v1 输出 42 并发布、Shell v2 成功及失败后重试、Python v3 再次输出 42、REST 工具和 Viewer 只读视图。1280 与 1440 桌面均未出现页面横向溢出。此次联调 API 临时补齐三个 Runner 配置返回字段，使用原有就绪路由；正式生产 Go 仍待负责人保存下面三个改动。

## internal/config/config.go

```diff
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -130,6 +130,9 @@
    }

    return Config{
+       SandboxRunnerURL:      runnerURL,
+       SandboxRunnerToken:    runnerToken,
+       SandboxRunnerTimeout:  executionTimeout + runnerGrace,
        HTTPAddr:              addr,
        DatabaseURL:           databaseURL,
        JWTSecretKey:          jwtSecretKey,
```

## internal/api/router.go

```diff
--- a/internal/api/router.go
+++ b/internal/api/router.go
@@ -2,6 +2,7 @@

 import (
    "context"
+   "errors"
    "net/http"
    "time"

@@ -19,6 +20,28 @@

 type ReadinessChecker interface {
    Ping(ctx context.Context) error
+}
+
+// ReadinessChecks 让一组探针复用路由已有的两秒总超时。
+type ReadinessChecks []func(context.Context) error
+
+func (checks ReadinessChecks) Ping(ctx context.Context) error {
+   if len(checks) == 0 {
+       return errors.New("no readiness checks configured")
+   }
+   for _, check := range checks {
+       if err := ctx.Err(); err != nil {
+           return err
+       }
+       if check == nil {
+           return errors.New("readiness check is nil")
+       }
+       // 每次就绪请求重新探测；任一失败就交给路由返回 503。
+       if err := check(ctx); err != nil {
+           return err
+       }
+   }
+   return ctx.Err()
 }

 type Services struct {
```

## cmd/server/main.go

```diff
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -128,7 +128,13 @@

    executor.ConfigureTools(toolRegistry)

-   handler := api.NewRouter(pool, iamService, modelService, promptService, api.Services{
+   // Redis 和 Runner 与数据库共用这次探针请求的时间预算。
+   checks := api.ReadinessChecks{
+       pool.Ping,
+       func(ctx context.Context) error { return redisClient.Ping(ctx).Err() },
+       runner.Check,
+   }
+   handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
        Agent:        agentService,
        Conversation: conversationService,
        Tool:         toolService,
```

## 测试接手

学员保存生产代码后，合入以下已验证的测试改动。配置测试已写入正式工作区。

internal/api/router_test.go

```diff
--- a/internal/api/router_test.go
+++ b/internal/api/router_test.go
@@ -10,12 +10,14 @@
    "github.com/jackc/pgx/v5/pgxpool"
    "github.com/yz1qaq/asterflow/internal/domain"
    "github.com/yz1qaq/asterflow/internal/platform/iam"
+   "github.com/yz1qaq/asterflow/internal/runtime/sandbox"
    "io"
    "mime"
    "net/http"
    "net/http/httptest"
    "os"
    "strings"
+   "sync/atomic"
    "testing"
    "time"
 )
@@ -548,3 +550,42 @@
    }
    check(tokens[1], ws.ID, "", 403, "")
 }
+
+func TestReadinessChecksIncludeRunner(t *testing.T) {
+   for _, tc := range []struct {
+       name         string
+       runnerStatus int
+       want         int
+   }{
+       {"ready", http.StatusOK, http.StatusOK},
+       {"unavailable", http.StatusServiceUnavailable, http.StatusServiceUnavailable},
+   } {
+       t.Run(tc.name, func(t *testing.T) {
+           var calls atomic.Int32
+           server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+               calls.Add(1)
+               if r.URL.Path != "/readyz" || r.Method != http.MethodGet {
+                   t.Error("unexpected runner request")
+               }
+               w.WriteHeader(tc.runnerStatus)
+           }))
+           defer server.Close()
+           client, err := sandbox.NewClient(server.URL, "fixture-token")
+           if err != nil {
+               t.Fatal(err)
+           }
+           ok := func(context.Context) error { return nil }
+           handler := NewRouter(ReadinessChecks{ok, ok, client.Check}, nil, nil, nil)
+           for _, path := range []string{"/healthz", "/readyz"} {
+               rec := httptest.NewRecorder()
+               handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
+               if path == "/healthz" && (rec.Code != http.StatusOK || calls.Load() != 0) {
+                   t.Fatalf("health code=%d calls=%d", rec.Code, calls.Load())
+               }
+               if path == "/readyz" && (rec.Code != tc.want || calls.Load() != 1) {
+                   t.Fatalf("ready code=%d calls=%d", rec.Code, calls.Load())
+               }
+           }
+       })
+   }
+}
```

cmd/server/run_test.go

```diff
--- a/cmd/server/run_test.go
+++ b/cmd/server/run_test.go
@@ -8,6 +8,7 @@
    "io"
    "net"
    "net/http"
+   "net/http/httptest"
    "os"
    "os/exec"
    "path/filepath"
@@ -365,7 +366,16 @@
    ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
    var output bytes.Buffer
    command := exec.CommandContext(ctx, binary)
-   command.Env = processEnvironment(addr)
+   // 使用独立的 Runner 就绪夹具，探针无需依赖开发者的 Docker 进程。
+   runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+       if r.Method != http.MethodGet || r.URL.Path != "/readyz" {
+           http.NotFound(w, r)
+           return
+       }
+       w.WriteHeader(http.StatusOK)
+   }))
+   defer runner.Close()
+   command.Env = append(processEnvironment(addr), "ASTERFLOW_SANDBOX_RUNNER_URL="+runner.URL)
    command.Stdout = &output
    command.Stderr = &output
    if err := command.Start(); err != nil {
```
