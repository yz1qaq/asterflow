# G08 平台连接独立 Runner

正式 Go 已保存详细结果转换和 Registry 装配。Eino 的参数判断仍依赖数据库 Schema。正式回归验证旧 Schema 情况通过、空 Schema 失败，临时替换判断后 sandbox 与 tooling 包 race 通过。

下列均为待学员保存的生产代码改动。平台读取与 Runner 共用的服务令牌、执行超时和独立的访问地址，并在 Engine 与 HTTP 试跑共同使用的 Registry 注入 Client。下批继续平台就绪探针。

internal/config/config.go

```diff
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -2,11 +2,13 @@

 import (
    "fmt"
+   "math"
    "net"
    "net/url"
    "os"
    "strconv"
    "strings"
+   "time"
    "unicode"
 )

@@ -20,6 +22,9 @@
    AutoseedAdminPassword string
    CredentialSecretKey   string
    ToolAllowedHosts      string
+   SandboxRunnerURL      string
+   SandboxRunnerToken    string
+   SandboxRunnerTimeout  time.Duration
 }

 func Load() (Config, error) {
@@ -100,7 +105,29 @@
        )
    }

+   runnerURL := os.Getenv("ASTERFLOW_SANDBOX_RUNNER_URL")
+   if runnerURL == "" {
+       runnerURL = "http://127.0.0.1:8081"
+   }
+   runnerToken := os.Getenv("ASTERFLOW_SANDBOX_RUNNER_TOKEN")
+   if len(runnerToken) < 32 || strings.IndexFunc(runnerToken, unicode.IsSpace) >= 0 {
+       return Config{}, fmt.Errorf("ASTERFLOW_SANDBOX_RUNNER_TOKEN must contain at least 32 bytes and no whitespace")
+   }
+
+   // HTTP 等待时间覆盖脚本执行，以及容器清理和结果传输。
+   const runnerGrace = 30 * time.Second
+   executionTimeout := 30 * time.Second
+   if raw := os.Getenv("ASTERFLOW_SANDBOX_TIMEOUT"); raw != "" {
+       executionTimeout, err = time.ParseDuration(raw)
+       if err != nil || executionTimeout <= 0 || executionTimeout > time.Duration(math.MaxInt64)-runnerGrace {
+           return Config{}, fmt.Errorf("invalid ASTERFLOW_SANDBOX_TIMEOUT")
+       }
+   }
+
    return Config{
+       SandboxRunnerURL:      runnerURL,
+       SandboxRunnerToken:    runnerToken,
+       SandboxRunnerTimeout:  executionTimeout + runnerGrace,
        HTTPAddr:              addr,
        DatabaseURL:           databaseURL,
        JWTSecretKey:          jwtSecretKey,
```

cmd/server/main.go

```diff
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -23,6 +23,7 @@
    "github.com/yz1qaq/asterflow/internal/runtime/engine"
    "github.com/yz1qaq/asterflow/internal/runtime/llm"
    "github.com/yz1qaq/asterflow/internal/runtime/promptcache"
+   "github.com/yz1qaq/asterflow/internal/runtime/sandbox"
    "github.com/yz1qaq/asterflow/internal/runtime/tooling"
 )

@@ -114,6 +115,12 @@
        return fmt.Errorf("initialize tool registry: %w", err)
    }
    toolRegistry.ConfigureVersionLoader(toolService)
+   // 试跑 API 和 Agent 共用这个 Registry，也共用同一个 Runner 客户端。
+   runner, err := sandbox.NewClientWithTimeout(cfg.SandboxRunnerURL, cfg.SandboxRunnerToken, cfg.SandboxRunnerTimeout)
+   if err != nil {
+       return fmt.Errorf("initialize sandbox runner client: %w", err)
+   }
+   toolRegistry.ConfigureSandbox(runner)
    executor.ConfigureTools(toolRegistry)

    handler := api.NewRouter(pool, iamService, modelService, promptService, api.Services{
```

internal/runtime/tooling/eino.go

```diff
--- a/internal/runtime/tooling/eino.go
+++ b/internal/runtime/tooling/eino.go
@@ -40,7 +40,7 @@

    // 提供模型选择工具和生成参数时需要的描述。
    info := &schema.ToolInfo{Name: target.Tool.Name, Desc: target.Tool.Description}
-   if len(target.Config.Schema) > 0 {
+   if len(built.InputSchema) > 0 {
        // 保留 definitions 等原始关键字，使 Schema 内的引用仍可解析。
        params := &jsonschema.Schema{Extras: maps.Clone(built.InputSchema)}
        info.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(params)
```
