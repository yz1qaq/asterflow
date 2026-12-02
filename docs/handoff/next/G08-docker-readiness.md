# G08 Docker 配置与就绪检查

状态：HTTP Handler 和 Docker 配置与就绪检查均已保存。正式 Go race、vet 与本机 Docker 检查通过。

固定 Final 的 `internal/runtime/sandbox/sandbox.go` 使用 Docker CLI。继续沿用镜像摘要、资源默认值和配置归一化。`New` 查找 CLI 和分配并发槽位。`Check` 先在一个最多三秒的子 context 中探测 Docker daemon，再按原请求 context 检查两个镜像是否安装。实现与固定 Final 行为一致，错误使用 `%w` 保留原因。

接到 `GET /readyz` 时，现有 Handler 会调用 `backend.Check`。Docker CLI 缺失、daemon 不可达或固定镜像缺失都应让这条路径返回 503。`GET /healthz` 继续由 Handler 直接回答进程是否在线。此批把真实 `Check` 准备好，等 `Execute` 一并实现后把 `Sandbox` 注入 Handler。

## 新建 `internal/runtime/sandbox/sandbox.go`

```go
package sandbox

import (
    "context"
    "errors"
    "fmt"
    "os/exec"
    "strings"
    "time"
)

// Config 定义 Runner 使用的镜像、资源上限和隔离策略。
type Config struct {
    PythonImage    string
    BashImage      string
    NetworkMode    string
    MemoryMB       int
    CPUs           float64
    PidsLimit      int
    Timeout        time.Duration
    TmpfsMB        int
    MaxCodeBytes   int
    MaxOutputBytes int
    MaxConcurrent  int
}

func DefaultConfig() Config {
    // 固定镜像摘要，避免同一标签更新后更换执行环境。
    return Config{
        PythonImage:    "python:3.12.11-slim-bookworm@sha256:519591d6871b7bc437060736b9f7456b8731f1499a57e22e6c285135ae657bf7",
        BashImage:      "busybox:1.37.0@sha256:9db7b59979c38555a39def84a31fb98b5296952f9e3afd4f6f11f05b07adfab0",
        NetworkMode:    "none",
        MemoryMB:       256,
        CPUs:           0.5,
        PidsLimit:      64,
        Timeout:        30 * time.Second,
        TmpfsMB:        64,
        MaxCodeBytes:   64 << 10,
        MaxOutputBytes: 1 << 20,
        MaxConcurrent:  4,
    }
}

// Sandbox 是 Runner 内部调用 Docker CLI 的执行后端。
type Sandbox struct {
    cfg        Config
    dockerPath string
    semaphore  chan struct{}
}

func New(cfg Config) *Sandbox {
    cfg = normalizeConfig(cfg)

    // 构造时只查找 CLI，Docker 是否可用由 Check 判定。
    path, _ := exec.LookPath("docker")
    return &Sandbox{
        cfg:        cfg,
        dockerPath: path,
        semaphore:  make(chan struct{}, cfg.MaxConcurrent),
    }
}

func normalizeConfig(cfg Config) Config {
    defaults := DefaultConfig()
    // 保留调用方提供的有效值，为未填写的配置补默认值。
    if cfg.PythonImage == "" {
        cfg.PythonImage = defaults.PythonImage
    }
    if cfg.BashImage == "" {
        cfg.BashImage = defaults.BashImage
    }
    if cfg.NetworkMode == "" {
        cfg.NetworkMode = defaults.NetworkMode
    }
    if cfg.MemoryMB <= 0 {
        cfg.MemoryMB = defaults.MemoryMB
    }
    if cfg.CPUs <= 0 {
        cfg.CPUs = defaults.CPUs
    }
    if cfg.PidsLimit <= 0 {
        cfg.PidsLimit = defaults.PidsLimit
    }
    if cfg.Timeout <= 0 {
        cfg.Timeout = defaults.Timeout
    }
    if cfg.TmpfsMB <= 0 {
        cfg.TmpfsMB = defaults.TmpfsMB
    }
    if cfg.MaxCodeBytes <= 0 {
        cfg.MaxCodeBytes = defaults.MaxCodeBytes
    }
    if cfg.MaxOutputBytes <= 0 {
        cfg.MaxOutputBytes = defaults.MaxOutputBytes
    }
    if cfg.MaxConcurrent <= 0 {
        cfg.MaxConcurrent = defaults.MaxConcurrent
    }
    return cfg
}

var ErrDockerUnavailable = errors.New("sandbox: docker 不可用（PATH 中找不到 docker）")

func (s *Sandbox) Available() bool {
    return s.dockerPath != ""
}

func (s *Sandbox) Check(ctx context.Context) error {
    if err := s.checkDaemon(ctx); err != nil {
        return err
    }

    // 就绪探针只确认两个固定镜像已经存在。
    for _, image := range []string{s.cfg.PythonImage, s.cfg.BashImage} {
        output, err := exec.CommandContext(ctx, s.dockerPath, "image", "inspect", image).CombinedOutput()
        if err != nil {
            return fmt.Errorf("sandbox image %s is not ready: %w: %s",
                image, err, strings.TrimSpace(string(output)))
        }
    }
    return nil
}

func (s *Sandbox) checkDaemon(ctx context.Context) error {
    if !s.Available() {
        return ErrDockerUnavailable
    }

    // 保留上游取消信号，并给 Docker daemon 的探测单独加上 3 秒上限。
    checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
    defer cancel()

    output, err := exec.CommandContext(checkCtx, s.dockerPath, "info", "--format", "{{.ServerVersion}}").CombinedOutput()
    if err != nil {
        return fmt.Errorf("sandbox: docker daemon 不可用: %w: %s",
            err, strings.TrimSpace(string(output)))
    }
    return nil
}
```

## 验收

临时候选使用替身 CLI 覆盖默认值、指定值、缺失 CLI、daemon 失败、镜像缺失和成功。`go test -race -count=1 ./internal/runtime/sandbox` 与 `go vet ./internal/runtime/sandbox` 通过。启用本机 Docker 专项检查后，实际 `docker info` 和两个按摘要指定的 `docker image inspect` 通过。同包 `sandbox_test.go` 已合入正式工作区并通过复验。接续[Docker 容器执行与结果收集](G08-docker-execute.md)。
