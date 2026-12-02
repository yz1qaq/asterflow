# G08 代码工具执行器

新建 internal/runtime/tooling/sandbox_exec.go。工具调用传入 code，执行器使用版本配置所选语言。详细执行路径把执行结果和错误交给本次调用的观察者。候选已通过普通 Runner、缺少 code、详细执行失败和回调失败用例；正式 Go 待学员保存。下一批连接 Client.RunDetailed 和 Registry，确保执行校验和模型声明共用固定 code Schema，审计持久化后续接入。

```go
package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type SandboxRunner interface {
	Run(ctx context.Context, language, code string) (string, error)
}

type DetailedSandboxRunner interface {
	RunDetailed(ctx context.Context, language, code string) (SandboxResult, error)
}

type SandboxResult struct {
	ExecutionID     string
	ContainerName   string
	Language        string
	Stdout          string
	Stderr          string
	ExitCode        int
	DurationMS      int64
	TimedOut        bool
	OutputTruncated bool
}

type SandboxObserver func(SandboxResult, error) error

type sandboxObserverKey struct{}

func WithSandboxObserver(ctx context.Context, observer SandboxObserver) context.Context {
	if observer == nil {
		return ctx
	}
	// 回调跟随本次工具调用的上下文，不放进共享执行器。
	return context.WithValue(ctx, sandboxObserverKey{}, observer)
}

func notifySandboxObserver(ctx context.Context, result SandboxResult, runErr error) error {
	observer, _ := ctx.Value(sandboxObserverKey{}).(SandboxObserver)
	if observer == nil {
		return nil
	}
	return observer(result, runErr)
}

type sandboxExecutor struct {
	sandbox  SandboxRunner
	language string
}

func newSandboxExecutor(runner SandboxRunner, language string) Executor {
	return &sandboxExecutor{sandbox: runner, language: language}
}

func (e *sandboxExecutor) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("parse code args: %w", err)
	}
	if in.Code == "" {
		return "", errors.New("empty code")
	}

	// 语言来自工具版本配置，模型只提供 code。
	detailed, ok := e.sandbox.(DetailedSandboxRunner)
	if !ok {
		return e.sandbox.Run(ctx, e.language, in.Code)
	}
	result, runErr := detailed.RunDetailed(ctx, e.language, in.Code)
	// 脚本失败也通知观察者，便于记录 stderr、退出码等信息。
	if err := notifySandboxObserver(ctx, result, runErr); err != nil {
		return result.Stdout, errors.Join(runErr, fmt.Errorf("persist sandbox audit: %w", err))
	}
	return result.Stdout, runErr
}
```
