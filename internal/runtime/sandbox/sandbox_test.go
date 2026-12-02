package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxReadiness(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx := context.Background()

	t.Run("missing CLI uses defaults", func(t *testing.T) {
		runner := New(Config{})
		if runner.Available() || runner.cfg != DefaultConfig() || cap(runner.semaphore) != 4 {
			t.Fatalf("unexpected default runner: %+v", runner)
		}
		if err := runner.Check(ctx); !errors.Is(err, ErrDockerUnavailable) {
			t.Fatalf("Check without docker = %v", err)
		}
	})

	t.Run("daemon and images", func(t *testing.T) {
		dir := t.TempDir()
		const docker = `#!/bin/sh
if [ "$1" = "info" ] && [ "$2" = "--format" ] && [ "$3" = "{{.ServerVersion}}" ]; then
	if [ "$G08_FIXTURE_DAEMON_DOWN" = "1" ]; then
		printf '%s\n' "fixture daemon unavailable" >&2
		exit 1
	fi
	printf '%s\n' "fixture version"
	exit 0
fi
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$#" = "3" ]; then
	case "$3" in
		fixture-python|fixture-bash) exit 0 ;;
		*) printf '%s\n' "fixture image missing" >&2; exit 1 ;;
	esac
fi
exit 2
`
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		t.Setenv("G08_FIXTURE_DAEMON_DOWN", "0")
		cfg := Config{PythonImage: "fixture-python", BashImage: "fixture-bash", MaxConcurrent: 2, Timeout: 8 * time.Second}
		runner := New(cfg)
		if !runner.Available() || runner.cfg.Timeout != 8*time.Second ||
			runner.cfg.MemoryMB != 256 || cap(runner.semaphore) != 2 {
			t.Fatalf("unexpected normalized runner: %+v", runner)
		}
		if err := runner.Check(ctx); err != nil {
			t.Fatal(err)
		}

		cfg.BashImage = "fixture-absent"
		if err := New(cfg).Check(ctx); err == nil || !strings.Contains(err.Error(), "fixture-absent") ||
			!strings.Contains(err.Error(), "fixture image missing") {
			t.Fatalf("missing image Check = %v", err)
		}

		t.Setenv("G08_FIXTURE_DAEMON_DOWN", "1")
		if err := New(cfg).Check(ctx); err == nil || !strings.Contains(err.Error(), "fixture daemon unavailable") ||
			strings.Contains(err.Error(), "fixture image missing") {
			t.Fatalf("unavailable daemon Check = %v", err)
		}
	})
}

func TestReadinessWithLocalDocker(t *testing.T) {
	if os.Getenv("ASTERFLOW_G08_DOCKER_SMOKE") != "1" {
		t.Skip("opt-in local Docker probe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := New(DefaultConfig()).Check(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("readiness: Docker daemon and both pinned images are available")
}
