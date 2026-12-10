package sandbox

import "errors"

// ErrCapacity 表示所有执行槽位都已占用，请求没有开始执行。
var ErrCapacity = errors.New("sandbox: runner capacity exhausted")

// Result 是一次沙箱执行返回的结构化结果。
type Result struct {
	ExecutionID     string `json:"execution_id"`
	ContainerName   string `json:"container_name"`
	Stdout          string `json:"stdout"`
	Stderr          string `json:"stderr"`
	ExitCode        int    `json:"exit_code"`
	DurationMS      int64  `json:"duration_ms"`
	TimedOut        bool   `json:"timed_out"`
	OutputTruncated bool   `json:"output_truncated"`
}
