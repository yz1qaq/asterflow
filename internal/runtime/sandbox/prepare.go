package sandbox

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
)

const runnerLabelKey = "org.asterflow.sandbox.runner"

// Prepare 在开始监听前检查 Docker、清理本 Runner 的遗留容器并准备镜像。
func (s *Sandbox) Prepare(ctx context.Context) error {
	if err := s.checkDaemon(ctx); err != nil {
		return err
	}

	if err := s.cleanupOrphans(ctx); err != nil {
		return fmt.Errorf("cleanup orphan sandbox containers: %w", err)
	}

	for _, image := range []string{s.cfg.PythonImage, s.cfg.BashImage} {
		// 已有镜像直接复用，只有本地检查失败才尝试拉取。
		inspectOutput, err := exec.CommandContext(
			ctx, s.dockerPath, "image", "inspect", image,
		).CombinedOutput()
		if err == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		log.Printf("sandbox image %s not ready, pulling before startup", image)
		pullOutput, err := exec.CommandContext(
			ctx, s.dockerPath, "pull", image,
		).CombinedOutput()
		if err != nil {
			return fmt.Errorf("pull sandbox image %s: %w: %s; inspect: %s",
				image, err,
				strings.TrimSpace(string(pullOutput)),
				strings.TrimSpace(string(inspectOutput)),
			)
		}
	}
	return nil
}

func (s *Sandbox) cleanupOrphans(ctx context.Context) error {
	// 只列出带有本 Runner 归属标签的容器，包括仍在运行的残留容器。
	label := runnerLabelKey + "=" + s.cfg.RunnerID
	output, err := exec.CommandContext(ctx, s.dockerPath, "ps", "-aq", "--filter", "label="+label).Output()
	if err != nil {
		return fmt.Errorf("list sandbox containers: %w", err)
	}

	ids := strings.Fields(string(output))
	if len(ids) == 0 {
		return nil
	}

	// 按 Docker 返回的 ID 清理，包含异常退出后仍在运行的容器。
	args := append([]string{"rm", "-f"}, ids...)
	if output, err := exec.CommandContext(ctx, s.dockerPath, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("remove sandbox containers: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
