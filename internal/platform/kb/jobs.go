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
	// 同步端和 worker 跨进程传递数据，先把正文和标识编码为 JSON。
	body, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("marshal ingest payload: %w", err)
	}

	// 同一知识库中的同一篇文档使用相同的队列任务 ID。
	taskID := fmt.Sprintf("ingest:%s:%s", p.KbID, p.DocumentID)
	return asynq.NewTask(TypeIngestDocument, body,
		asynq.TaskID(taskID), asynq.Queue("default")), nil
}

func (s *Service) HandleIngest() asynq.HandlerFunc {
	// 注册时返回回调；worker 取到具体任务后才会执行回调。
	return func(ctx context.Context, t *asynq.Task) error {
		var p IngestPayload
		if err := json.Unmarshal(t.Payload(), &p); err != nil {
			return fmt.Errorf("unmarshal ingest payload: %w", err)
		}

		return s.IngestDocument(ctx, p.KbID, p.DocumentID, p.Content)
	}
}
