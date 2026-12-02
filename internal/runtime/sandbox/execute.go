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
		"--label", runnerLabelKey + "=" + s.cfg.RunnerID,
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
