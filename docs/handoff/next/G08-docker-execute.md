# G08 Docker 容器执行与结果收集

状态：Docker 配置与容器执行均已由负责人保存。已合入同包回归，正式 Go race、vet 和真实 Docker 验证通过。

固定 Final 保留 Docker CLI、受限容器、代码标准输入、并发限制、执行超时、超时或取消后的单容器清理与结构化结果。本批把执行方法整理在同一个 `sandbox` 包的 `execute.go`，容器名由 `buildArgs` 直接组装。本包 `limitedBuffer` 使用命名字段保存 `bytes.Buffer`，输出复制统一进入限额 `Write`。

Runner Handler 把请求 context、解释器名、代码传入 `Execute`。输入通过检查且有空闲槽位后启动一次性容器，stdout 和 stderr 分别限量保存。脚本退出非零时仍保留结果。撤销或超时后用独立的短 context 清理这个执行 ID 命名的容器，随后归还槽位。

## 新建 `internal/runtime/sandbox/execute.go`

```go
package sandbox

import (
    "bytes"
    "context"
    "crypto/rand"
    "encoding/hex"
    "errors"
    "fmt"
    "log"
    "os/exec"
    "strconv"
    "strings"
    "time"
)

func (s *Sandbox) Execute(ctx context.Context, language, code string) (Result, error) {
    started := time.Now()
    result := Result{ExecutionID: newExecutionID(), ExitCode: -1}
    if !s.Available() {
        return result, ErrDockerUnavailable
    }
    if len(code) == 0 {
        return result, errors.New("sandbox: 代码不能为空")
    }
    if len(code) > s.cfg.MaxCodeBytes {
        return result, fmt.Errorf("sandbox: 代码超过 %d 字节上限", s.cfg.MaxCodeBytes)
    }

    containerName := "asterflow-sandbox-" + result.ExecutionID
    args, err := s.buildArgs(language, containerName)
    if err != nil {
        return result, err
    }

    // 已取消的请求直接返回，有效请求只在存在空闲槽位时启动。
    if err := ctx.Err(); err != nil {
        return result, err
    }
    select {
    case s.semaphore <- struct{}{}:
        defer func() { <-s.semaphore }()
    default:
        return result, ErrCapacity
    }

    runCtx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
    defer cancel()
    result.ContainerName = containerName

    // 代码进入容器的标准输入，Docker 参数由 Runner 生成。
    cmd := exec.CommandContext(runCtx, s.dockerPath, args...)
    cmd.Stdin = strings.NewReader(code)
    stdout := limitedBuffer{limit: s.cfg.MaxOutputBytes}
    stderr := limitedBuffer{limit: s.cfg.MaxOutputBytes}
    cmd.Stdout = &stdout
    cmd.Stderr = &stderr

    err = cmd.Run()
    result.Stdout = stdout.buf.String()
    result.Stderr = stderr.buf.String()
    result.OutputTruncated = stdout.truncated || stderr.truncated
    result.DurationMS = time.Since(started).Milliseconds()
    var exitErr *exec.ExitError
    if err == nil {
        result.ExitCode = 0
    } else if errors.As(err, &exitErr) {
        result.ExitCode = exitErr.ExitCode()
    }

    if runErr := runCtx.Err(); runErr != nil {
        result.TimedOut = errors.Is(runErr, context.DeadlineExceeded)

        // CLI 被终止后容器可能仍在运行，用独立的短 context 清理本次容器。
        cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cleanupCancel()
        output, cleanupErr := exec.CommandContext(cleanupCtx, s.dockerPath, "rm", "-f", containerName).CombinedOutput()
        if cleanupErr != nil {
            log.Printf("sandbox cleanup failed container=%s error=%v output=%s",
                containerName, cleanupErr, strings.TrimSpace(string(output)))
        }
        if result.TimedOut {
            return result, fmt.Errorf("sandbox: 执行超时（%s）", s.cfg.Timeout)
        }
        return result, fmt.Errorf("sandbox: 执行取消: %w", runErr)
    }
    if err != nil {
        return result, fmt.Errorf("sandbox: 执行失败: %w: %s", err, strings.TrimSpace(result.Stderr))
    }
    return result, nil
}

func (s *Sandbox) buildArgs(language, containerName string) ([]string, error) {
    // 两种语言共用隔离设置，最后再选择镜像和解释器。
    args := []string{
        "run", "--name", containerName, "--rm", "-i",
        "--network", s.cfg.NetworkMode,
        "--read-only",
        "--tmpfs", "/tmp:rw,noexec,nosuid,size=" + strconv.Itoa(s.cfg.TmpfsMB) + "m",
        "--memory", strconv.Itoa(s.cfg.MemoryMB) + "m",
        "--cpus", strconv.FormatFloat(s.cfg.CPUs, 'f', -1, 64),
        "--pids-limit", strconv.Itoa(s.cfg.PidsLimit),
        "--cap-drop", "ALL",
        "--security-opt", "no-new-privileges",
        "--user", "65534:65534",
        "--workdir", "/tmp",
        "--env", "HOME=/tmp",
        "--env", "PYTHONDONTWRITEBYTECODE=1",
        "--ulimit", "nofile=128:128",
    }
    switch language {
    case "python", "code_run_python":
        return append(args, s.cfg.PythonImage, "python", "-c", "import sys; exec(sys.stdin.read())"), nil
    case "bash", "sh", "code_run_bash":
        return append(args, s.cfg.BashImage, "sh", "-s"), nil
    default:
        return nil, fmt.Errorf("sandbox: 不支持的语言 %q", language)
    }
}

func newExecutionID() string {
    var raw [8]byte
    if _, err := rand.Read(raw[:]); err == nil {
        return hex.EncodeToString(raw[:])
    }
    return strconv.FormatInt(time.Now().UnixNano(), 36)
}

type limitedBuffer struct {
    buf       bytes.Buffer
    limit     int
    truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
    size := len(p)
    remaining := b.limit - b.buf.Len()
    if size > remaining {
        p = p[:remaining]
        b.truncated = true
    }
    _, _ = b.buf.Write(p)

    // 超出的字节已丢弃，仍报告整块已处理，继续排空进程输出。
    return size, nil
}
```

## 验收

临时候选的 `go test -race -count=1 ./internal/runtime/sandbox` 和 `go vet ./internal/runtime/sandbox` 通过。使用本机 Docker 的测试验证 Handler 接实际后端、Python 输出 `42`、Shell 输出 `ok`、退出码 2 时保留双输出、stdout 与 stderr 分别截断到 64 字节，以及执行超时后容器已清理。参数与并发槽位分支由独立单元测试覆盖。`execute_test.go` 已合入正式工作区，启用真实 Docker 专项后复验通过。接续[镜像准备与独立 Runner 入口](G08-runner-startup.md)。
