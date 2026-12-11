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
	// 重启后继续使用相同的归属标识。同一 Docker daemon 上各 Runner 使用不同 ID。
	cfg.RunnerID = getenv("ASTERFLOW_SANDBOX_RUNNER_ID", addr)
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
