# G08 镜像准备与 Runner 进程入口

状态：Docker 执行已在正式工作区通过测试。启动实现已保存到正式工作区并通过进程级验证。

固定 Final 由 `cmd/sandbox-runner` 启动独立 HTTP 进程，先准备 Docker 和镜像，再组装 `sandbox.NewHandler(runner, token)`。本批把镜像准备放在 `prepare.go`，独立进程默认监听本机回环地址，Compose 接入时再显式指定服务监听地址。HTTP 请求上下文继承进程信号的取消。进程退出时等待执行后端清理本次容器。

遗留容器回收仍在 G08。固定 Final 的启动清理按名称匹配，后续在 AsterFlow 明确 Runner 的容器归属后再实现异常退出的恢复。本批已支持运行中收到 SIGTERM 后清理这次执行的容器。

## 新建 `internal/runtime/sandbox/prepare.go`

```go
package sandbox

import (
    "context"
    "fmt"
    "log"
    "os/exec"
    "strings"
)

// Prepare 在开始监听前确认 Docker 可用，并准备执行镜像。
func (s *Sandbox) Prepare(ctx context.Context) error {
    if err := s.checkDaemon(ctx); err != nil {
        return err
    }
    for _, image := range []string{s.cfg.PythonImage, s.cfg.BashImage} {
        // 已有镜像直接复用，只有本地检查失败才尝试拉取。
        inspectOutput, err := exec.CommandContext(ctx, s.dockerPath, "image", "inspect", image).CombinedOutput()
        if err == nil {
            continue
        }
        if err := ctx.Err(); err != nil {
            return err
        }
        log.Printf("sandbox image %s not ready, pulling before startup", image)
        pullOutput, err := exec.CommandContext(ctx, s.dockerPath, "pull", image).CombinedOutput()
        if err != nil {
            return fmt.Errorf("pull sandbox image %s: %w: %s; inspect: %s",
                image, err, strings.TrimSpace(string(pullOutput)), strings.TrimSpace(string(inspectOutput)))
        }
    }
    return nil
}
```

## 新建 `cmd/sandbox-runner/main.go`

```go
package main

import (
    "context"
    "errors"
    "fmt"
    "log"
    "math"
    "net"
    "net/http"
    "os"
    "os/signal"
    "strconv"
    "syscall"
    "time"

    "github.com/yz1qaq/asterflow/internal/runtime/sandbox"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()

    if err := run(ctx); err != nil {
        log.Printf("sandbox runner: %v", err)
        os.Exit(1)
    }
}

func run(ctx context.Context) error {
    addr := getenv("ASTERFLOW_SANDBOX_RUNNER_ADDR", "127.0.0.1:8081")
    token := os.Getenv("ASTERFLOW_SANDBOX_RUNNER_TOKEN")
    if len(token) < 32 {
        return errors.New("ASTERFLOW_SANDBOX_RUNNER_TOKEN must contain at least 32 bytes")
    }

    cfg := sandbox.DefaultConfig()
    cfg.PythonImage = getenv("ASTERFLOW_SANDBOX_PYTHON_IMAGE", cfg.PythonImage)
    cfg.BashImage = getenv("ASTERFLOW_SANDBOX_BASH_IMAGE", cfg.BashImage)
    cfg.MemoryMB = getenvInt("ASTERFLOW_SANDBOX_MEMORY_MB", cfg.MemoryMB)
    cfg.CPUs = getenvFloat("ASTERFLOW_SANDBOX_CPUS", cfg.CPUs)
    cfg.PidsLimit = getenvInt("ASTERFLOW_SANDBOX_PIDS_LIMIT", cfg.PidsLimit)
    cfg.TmpfsMB = getenvInt("ASTERFLOW_SANDBOX_TMPFS_MB", cfg.TmpfsMB)
    cfg.MaxCodeBytes = getenvInt("ASTERFLOW_SANDBOX_MAX_CODE_BYTES", cfg.MaxCodeBytes)
    cfg.MaxOutputBytes = getenvInt("ASTERFLOW_SANDBOX_MAX_OUTPUT_BYTES", cfg.MaxOutputBytes)
    cfg.MaxConcurrent = getenvInt("ASTERFLOW_SANDBOX_MAX_CONCURRENT", cfg.MaxConcurrent)
    cfg.Timeout = getenvDuration("ASTERFLOW_SANDBOX_TIMEOUT", cfg.Timeout)

    // 网络策略固定在独立 Runner 中。
    cfg.NetworkMode = "none"
    runner := sandbox.New(cfg)

    // Docker 与镜像准备好后，再开放 HTTP 监听。
    prepareCtx, cancelPrepare := context.WithTimeout(ctx, 10*time.Minute)
    err := runner.Prepare(prepareCtx)
    cancelPrepare()
    if ctx.Err() != nil {
        return nil
    }
    if err != nil {
        return fmt.Errorf("prepare sandbox runner: %w", err)
    }

    listener, err := net.Listen("tcp", addr)
    if err != nil {
        return fmt.Errorf("listen HTTP: %w", err)
    }
    defer listener.Close()

    server := &http.Server{
        Handler: sandbox.NewHandler(runner, token),
        BaseContext: func(net.Listener) context.Context {
            // 进程收到退出信号时，执行中的请求也会收到取消信号。
            return ctx
        },
        ReadHeaderTimeout: 5 * time.Second,
        ReadTimeout:       10 * time.Second,
        WriteTimeout:      cfg.Timeout + 30*time.Second,
        IdleTimeout:       60 * time.Second,
    }
    log.Printf("sandbox runner listening on %s", listener.Addr())

    serveErr := make(chan error, 1)
    go func() {
        serveErr <- server.Serve(listener)
    }()

    select {
    case err = <-serveErr:
    case <-ctx.Done():
        // 另外给正在退出的请求一段时间返回结果并清理容器。
        shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
        defer cancel()
        if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
            _ = server.Close()
            <-serveErr
            return fmt.Errorf("shutdown HTTP: %w", shutdownErr)
        }
        err = <-serveErr
    }
    if err != nil && !errors.Is(err, http.ErrServerClosed) {
        return fmt.Errorf("serve HTTP: %w", err)
    }
    return nil
}

func getenv(key, fallback string) string {
    if value := os.Getenv(key); value != "" {
        return value
    }
    return fallback
}

func getenvInt(key string, fallback int) int {
    value, err := strconv.Atoi(os.Getenv(key))
    if err != nil || value <= 0 {
        return fallback
    }
    return value
}

func getenvFloat(key string, fallback float64) float64 {
    value, err := strconv.ParseFloat(os.Getenv(key), 64)
    if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
        return fallback
    }
    return value
}

func getenvDuration(key string, fallback time.Duration) time.Duration {
    value, err := time.ParseDuration(os.Getenv(key))
    if err != nil || value <= 0 {
        return fallback
    }
    return value
}
```

## 验收

候选通过 `go test -race -count=1 ./internal/runtime/sandbox ./cmd/sandbox-runner`、`go vet` 和构建。替身 CLI 覆盖镜像缓存命中、缺失后拉取、拉取失败。真实独立进程使用本机回环端口和缓存镜像，验证健康与就绪、无令牌请求返回 401、Python 输出 42。发送 SIGTERM 时，进行中的请求收到了取消结果，返回的容器名对应的容器已删除，Runner 正常退出。镜像准备回归已合入正式工作区，正式 Runner 进程也已复验通过。
