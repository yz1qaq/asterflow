# 记录任务阶段和文档结果

在 kb 包中新建 ingest.go 并写入完整代码。 沿用 Final 的五个阶段以及 markDoc 的读取、修改、写回。同步查询不到旧文档是首次发现，摄取结束查不到文档则是错误。 候选在临时覆盖层通过 Store 替身验证。

```go
package kb

import (
	"context"
	"fmt"
	"time"
)

// 摄取任务的执行阶段，对应 kb_ingest_jobs.stage。
const (
	StageParse = "parse"
	StageChunk = "chunk"
	StageEmbed = "embed"
	StageIndex = "index"
	StageDone  = "done"
)

// markDoc 将本次摄取的结果写回已有的文档记录。
func (s *Service) markDoc(ctx context.Context, documentID, status string) error {
	doc, err := s.store.GetDocument(ctx, documentID)
	if err != nil {
		return fmt.Errorf("get document %s: %w", documentID, err)
	}
	if doc == nil {
		return fmt.Errorf("document %s not found", documentID)
	}

	// 复用已查到的记录，保留来源、哈希和所属知识库。
	doc.Status = status
	if status == "processed" {
		now := time.Now()
		doc.IngestedAt = &now
	}

	return s.store.UpsertDocument(ctx, doc)
}
```
