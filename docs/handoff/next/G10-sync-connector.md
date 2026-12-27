# 同步 Markdown 目录并增量投递摄取任务

在 import 增加 time、github.com/yz1qaq/asterflow/internal/connector/markdown_folder（包名 markdownfolder）和 github.com/yz1qaq/asterflow/internal/domain；在已有 docID 函数之后追加下面的类型和两个方法。

沿用 Final 的 syncConnector、同步/异步两种分支及 SyncResult，复用已有 readDocument。Markdown 连接器一次枚举全部文件。外部 HTTP 入口后续经允许目录校验接入。

```go
type SyncResult struct {
	Listed   int `json:"listed"`
	Ingested int `json:"ingested"`
	Skipped  int `json:"skipped"`
}

func (s *Service) SyncMarkdownFolder(ctx context.Context, kbID, rootPath string) (*SyncResult, error) {
	// 连接器负责访问文件，通用同步流程负责判断和投递。
	return s.syncConnector(ctx, kbID, markdownfolder.New(rootPath))
}

func (s *Service) syncConnector(ctx context.Context, kbID string, conn connector.Connector) (*SyncResult, error) {
	if _, err := s.store.GetKB(ctx, kbID); err != nil {
		return nil, fmt.Errorf("get kb: %w", err)
	}

	// 当前 Markdown 连接器一次返回全部文档，下一页游标为空。
	metas, _, err := conn.ListDocuments(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	result := &SyncResult{Listed: len(metas)}

	for _, meta := range metas {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		id := docID(kbID, meta.ID)
		existing, err := s.store.GetDocument(ctx, id)
		if err != nil {
			return result, fmt.Errorf("get document %s: %w", meta.ID, err)
		}
		// 上一次处理成功且内容未变，才能复用已有索引。
		if existing != nil && existing.Hash == meta.Hash && existing.Status == "processed" {
			result.Skipped++
			continue
		}

		content, err := readDocument(ctx, conn, meta.ID)
		if err != nil {
			return result, err
		}
		doc := &domain.KbDocument{
			ID: id, KbID: kbID, SourceURI: meta.ID, SourceType: "connector",
			Hash: meta.Hash, Classification: "internal", Status: "pending",
			CreatedAt: time.Now(),
		}
		// 先保存 pending 文档，worker 处理时才能按这个 ID 查到记录。
		if err := s.store.UpsertDocument(ctx, doc); err != nil {
			return result, fmt.Errorf("upsert document %s: %w", meta.ID, err)
		}

		if s.enqueuer != nil {
			task, err := NewIngestTask(IngestPayload{
				KbID: kbID, DocumentID: id, Content: string(content),
			})
			if err != nil {
				return result, fmt.Errorf("build ingest task %s: %w", meta.ID, err)
			}
			if _, err := s.enqueuer.Enqueue(task); err != nil {
				return result, fmt.Errorf("enqueue ingest %s: %w", meta.ID, err)
			}
		} else {
			// Final 的进程内路径，与 worker 共用同一套摄取实现。
			if err := s.IngestDocument(ctx, kbID, id, string(content)); err != nil {
				return result, fmt.Errorf("ingest document %s: %w", meta.ID, err)
			}
		}
		result.Ingested++
	}
	return result, nil
}
```
