# G08 Runner 启动时回收遗留容器

固定 Final 在 Prepare 中确认 Docker 可用后调用 cleanupOrphans，随后准备固定镜像并启动 HTTP。现有执行路径用 --rm 自动移除退出容器，并在单次请求取消时按本次容器名清理。启动回收负责处理 Runner 进程异常退出时留下的容器。

沿用上述启动顺序，按归属标签取代按名称前缀筛选。配置项 ASTERFLOW_SANDBOX_RUNNER_ID 缺省取 Runner 监听地址。同一个 Docker daemon 上的多个 Runner 必须使用各自唯一且重启时不变的 ID。部署修改监听地址时，显式固定已有 ID 可延续原容器的归属。此改动之前启动的容器没有归属标签。

本批生产 Go 和定向回归已在 G08 收尾时保存。以下为代码差异。

```diff
--- a/internal/runtime/sandbox/sandbox.go
+++ b/internal/runtime/sandbox/sandbox.go
@@ -11,6 +11,7 @@

 // Config 定义 Runner 使用的镜像、资源上限和隔离策略。
 type Config struct {
+   RunnerID       string
    PythonImage    string
    BashImage      string
    NetworkMode    string
@@ -27,6 +28,7 @@
 func DefaultConfig() Config {
    // 固定镜像摘要，避免同一标签更新后更换执行环境。
    return Config{
+       RunnerID:       "local",
        PythonImage:    "python:3.12.11-slim-bookworm@sha256:519591d6871b7bc437060736b9f7456b8731f1499a57e22e6c285135ae657bf7",
        BashImage:      "busybox:1.37.0@sha256:9db7b59979c38555a39def84a31fb98b5296952f9e3afd4f6f11f05b07adfab0",
        NetworkMode:    "none",
@@ -64,6 +66,9 @@
    defaults := DefaultConfig()

    // 保留调用方提供的有效值，为未填写的配置补默认值。
+   if cfg.RunnerID == "" {
+       cfg.RunnerID = defaults.RunnerID
+   }
    if cfg.PythonImage == "" {
        cfg.PythonImage = defaults.PythonImage
    }
--- a/cmd/sandbox-runner/main.go
+++ b/cmd/sandbox-runner/main.go
@@ -35,6 +35,8 @@
    }

    cfg := sandbox.DefaultConfig()
+   // 重启后继续使用相同的归属标识。同一 Docker daemon 上各 Runner 使用不同 ID。
+   cfg.RunnerID = getenv("ASTERFLOW_SANDBOX_RUNNER_ID", addr)
    cfg.PythonImage = getenv("ASTERFLOW_SANDBOX_PYTHON_IMAGE", cfg.PythonImage)
    cfg.BashImage = getenv("ASTERFLOW_SANDBOX_BASH_IMAGE", cfg.BashImage)
    cfg.MemoryMB = getenvInt("ASTERFLOW_SANDBOX_MEMORY_MB", cfg.MemoryMB)
--- a/internal/runtime/sandbox/prepare.go
+++ b/internal/runtime/sandbox/prepare.go
@@ -8,10 +8,16 @@
    "strings"
 )

-// Prepare 在开始监听前确认 Docker 可用，并准备执行镜像。
+const runnerLabelKey = "org.asterflow.sandbox.runner"
+
+// Prepare 在开始监听前检查 Docker、清理本 Runner 的遗留容器并准备镜像。
 func (s *Sandbox) Prepare(ctx context.Context) error {
    if err := s.checkDaemon(ctx); err != nil {
        return err
+   }
+
+   if err := s.cleanupOrphans(ctx); err != nil {
+       return fmt.Errorf("cleanup orphan sandbox containers: %w", err)
    }

    for _, image := range []string{s.cfg.PythonImage, s.cfg.BashImage} {
@@ -40,3 +46,24 @@
    }
    return nil
 }
+
+func (s *Sandbox) cleanupOrphans(ctx context.Context) error {
+   // 只列出带有本 Runner 归属标签的容器，包括仍在运行的残留容器。
+   label := runnerLabelKey + "=" + s.cfg.RunnerID
+   output, err := exec.CommandContext(ctx, s.dockerPath, "ps", "-aq", "--filter", "label="+label).Output()
+   if err != nil {
+       return fmt.Errorf("list sandbox containers: %w", err)
+   }
+
+   ids := strings.Fields(string(output))
+   if len(ids) == 0 {
+       return nil
+   }
+
+   // 按 Docker 返回的 ID 清理，包含异常退出后仍在运行的容器。
+   args := append([]string{"rm", "-f"}, ids...)
+   if output, err := exec.CommandContext(ctx, s.dockerPath, args...).CombinedOutput(); err != nil {
+       return fmt.Errorf("remove sandbox containers: %w: %s", err, strings.TrimSpace(string(output)))
+   }
+   return nil
+}
--- a/internal/runtime/sandbox/execute.go
+++ b/internal/runtime/sandbox/execute.go
@@ -97,6 +97,7 @@
    // 两种语言共用隔离设置，最后再选择镜像和解释器。
    args := []string{
        "run", "--name", containerName, "--rm", "-i",
+       "--label", runnerLabelKey + "=" + s.cfg.RunnerID,
        "--network", s.cfg.NetworkMode,
        "--read-only",
        "--tmpfs", "/tmp:rw,noexec,nosuid,size=" + strconv.Itoa(s.cfg.TmpfsMB) + "m",
```

## 验收

模拟 Docker 回归检查标签、空结果和参数。独立 Runner 的真实 Docker 验收确认仅删除了当前 Runner ID 的测试容器，其他归属的测试容器保留。见 [G08 验收记录](../../delivery/G08-VERIFICATION.md)。

```diff
--- a/internal/runtime/sandbox/prepare_test.go
+++ b/internal/runtime/sandbox/prepare_test.go
@@ -72,3 +72,49 @@
        })
    }
 }
+
+func TestPrepareCleansOnlyItsRunnerContainers(t *testing.T) {
+   for _, ids := range []string{"", "abc123 def456"} {
+       t.Run("ids="+ids, func(t *testing.T) {
+           dir := t.TempDir()
+           logPath := filepath.Join(dir, "commands")
+           t.Setenv("G08_DOCKER_LOG", logPath)
+           t.Setenv("G08_CONTAINER_IDS", ids)
+           const script = `#!/bin/sh
+printf '%s\n' "$*" >> "$G08_DOCKER_LOG"
+case "$1" in
+    info|image) exit 0 ;;
+    ps)
+        [ "$#" -eq 4 ] && [ "$2" = '-aq' ] && [ "$3" = '--filter' ] &&
+            [ "$4" = 'label=org.asterflow.sandbox.runner=runner-a' ] || exit 2
+        for id in $G08_CONTAINER_IDS; do printf '%s\n' "$id"; done
+        ;;
+    rm) [ "$*" = 'rm -f abc123 def456' ] ;;
+    *) exit 2 ;;
+esac
+`
+           dockerPath := filepath.Join(dir, "docker")
+           if err := os.WriteFile(dockerPath, []byte(script), 0o700); err != nil {
+               t.Fatal(err)
+           }
+           runner := New(Config{RunnerID: "runner-a"})
+           runner.dockerPath = dockerPath
+           args, err := runner.buildArgs("python", "fixture")
+           if err != nil || !strings.Contains(strings.Join(args, " "), "--label org.asterflow.sandbox.runner=runner-a") {
+               t.Fatalf("run args=%v, err=%v", args, err)
+           }
+           if err := runner.Prepare(t.Context()); err != nil {
+               t.Fatal(err)
+           }
+           commands, err := os.ReadFile(logPath)
+           if err != nil {
+               t.Fatal(err)
+           }
+           log := string(commands)
+           if !strings.Contains(log, "ps -aq --filter label=org.asterflow.sandbox.runner=runner-a\n") ||
+               strings.Contains(log, "rm -f ") != (ids != "") {
+               t.Fatalf("unexpected commands:\n%s", log)
+           }
+       })
+   }
+}
```
