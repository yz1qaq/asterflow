# 将单篇摄取封装成 Asynq 任务

先在 AsterFlow 根目录运行 go get github.com/hibiken/asynq@v0.24.1，然后在 kb 包下新建 jobs.go，写入完整代码。

固定 Final 对应 platform/kb/jobs.go。NewIngestTask 构造任务；HandleIngest 返回 worker 的回调。实际入队、Redis 和启动 worker 在后续接线。

```go
package kb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
)

const TypeIngestDocument = "kb_ingest_document"

type IngestPayload struct {
	KbID       string `json:"kb_id"`
	DocumentID string `json:"document_id"`
	Content    string `json:"content"`
}

func NewIngestTask(p IngestPayload) (*asynq.Task, error) {
	// 跨进程传递的是正文和标识，因此先序列化成 JSON。
	body, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("marshal ingest payload: %w", err)
	}

	// 同一知识库、同一文档使用相同的队列任务 ID。
	taskID := fmt.Sprintf("ingest:%s:%s", p.KbID, p.DocumentID)
	return asynq.NewTask(TypeIngestDocument, body,
		asynq.TaskID(taskID), asynq.Queue("default")), nil
}

func (s *Service) HandleIngest() asynq.HandlerFunc {
	// 注册时返回函数。worker 取到具体任务后才会执行这个函数体。
	return func(ctx context.Context, t *asynq.Task) error {
		var p IngestPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("unmarshal ingest payload: %w", err)
		}
		return s.IngestDocument(ctx, p.KbID, p.DocumentID, p.Content)
	}
}
```
