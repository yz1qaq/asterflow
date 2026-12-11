package sandbox

import (
	"context"

	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

func (s *Sandbox) Run(ctx context.Context, language, code string) (string, error) {
	result, err := s.Execute(ctx, language, code)
	return result.Stdout, err
}

func (s *Sandbox) RunDetailed(ctx context.Context, language, code string) (tooling.SandboxResult, error) {
	result, err := s.Execute(ctx, language, code)
	return detailedResult(language, result), err
}

func (c *Client) RunDetailed(ctx context.Context, language, code string) (tooling.SandboxResult, error) {
	// 脚本失败时也保留 Runner 返回的退出码、标准输出和错误输出。
	result, err := c.Execute(ctx, language, code)
	return detailedResult(language, result), err
}

func detailedResult(language string, result Result) tooling.SandboxResult {
	return tooling.SandboxResult{
		ExecutionID:     result.ExecutionID,
		ContainerName:   result.ContainerName,
		Language:        language,
		Stdout:          result.Stdout,
		Stderr:          result.Stderr,
		ExitCode:        result.ExitCode,
		DurationMS:      result.DurationMS,
		TimedOut:        result.TimedOut,
		OutputTruncated: result.OutputTruncated,
	}
}
