package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareRunnerImages(t *testing.T) {
	for _, tc := range []struct {
		name, missing       string
		pullFails           bool
		wantPull, wantError bool
	}{
		{name: "cached"},
		{name: "pull missing", missing: "fixture-bash", wantPull: true},
		{name: "pull error", missing: "fixture-python", pullFails: true, wantPull: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "commands")
			t.Setenv("G08_DOCKER_LOG", logPath)
			t.Setenv("G08_DOCKER_MISSING", tc.missing)
			t.Setenv("G08_DOCKER_PULL_FAILS", "")
			if tc.pullFails {
				t.Setenv("G08_DOCKER_PULL_FAILS", "1")
			}
			t.Setenv("PATH", dir)
			const script = `#!/bin/sh
printf '%s\n' "$*" >> "$G08_DOCKER_LOG"
case "$1" in
    info) exit 0 ;;
    ps) exit 0 ;;
    image)
        [ "$2" = inspect ] || exit 2
        if [ "$3" = "$G08_DOCKER_MISSING" ]; then
            printf '%s\n' "fixture image missing" >&2
            exit 1
        fi
        exit 0 ;;
    pull)
        if [ "$G08_DOCKER_PULL_FAILS" = "1" ]; then
            printf '%s\n' "fixture pull failed" >&2
            exit 1
        fi
        exit 0 ;;
    *) exit 2 ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}

			runner := New(Config{PythonImage: "fixture-python", BashImage: "fixture-bash"})
			err := runner.Prepare(context.Background())
			if (err != nil) != tc.wantError ||
				(tc.wantError && (!strings.Contains(err.Error(), tc.missing) || !strings.Contains(err.Error(), "fixture pull failed"))) {
				t.Fatalf("Prepare error: %v", err)
			}
			commands, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(commands), "pull "); got != tc.wantPull {
				t.Fatalf("commands:\n%s", commands)
			}
			if tc.wantPull && !strings.Contains(string(commands), "pull "+tc.missing) {
				t.Fatalf("did not pull missing image:\n%s", commands)
			}
		})
	}
}

func TestPrepareCleansOnlyItsRunnerContainers(t *testing.T) {
	for _, ids := range []string{"", "abc123 def456"} {
		t.Run("ids="+ids, func(t *testing.T) {
			dir := t.TempDir()
			logPath := filepath.Join(dir, "commands")
			t.Setenv("G08_DOCKER_LOG", logPath)
			t.Setenv("G08_CONTAINER_IDS", ids)
			const script = `#!/bin/sh
printf '%s\n' "$*" >> "$G08_DOCKER_LOG"
case "$1" in
    info|image) exit 0 ;;
    ps)
        [ "$#" -eq 4 ] && [ "$2" = '-aq' ] && [ "$3" = '--filter' ] &&
            [ "$4" = 'label=org.asterflow.sandbox.runner=runner-a' ] || exit 2
        for id in $G08_CONTAINER_IDS; do printf '%s\n' "$id"; done
        ;;
    rm) [ "$*" = 'rm -f abc123 def456' ] ;;
    *) exit 2 ;;
esac
`
			dockerPath := filepath.Join(dir, "docker")
			if err := os.WriteFile(dockerPath, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			runner := New(Config{RunnerID: "runner-a"})
			runner.dockerPath = dockerPath
			args, err := runner.buildArgs("python", "fixture")
			if err != nil || !strings.Contains(strings.Join(args, " "), "--label org.asterflow.sandbox.runner=runner-a") {
				t.Fatalf("run args=%v, err=%v", args, err)
			}
			if err := runner.Prepare(t.Context()); err != nil {
				t.Fatal(err)
			}
			commands, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			log := string(commands)
			if !strings.Contains(log, "ps -aq --filter label=org.asterflow.sandbox.runner=runner-a\n") ||
				strings.Contains(log, "rm -f ") != (ids != "") {
				t.Fatalf("unexpected commands:\n%s", log)
			}
		})
	}
}
