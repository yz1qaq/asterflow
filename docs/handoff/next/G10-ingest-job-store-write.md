# 摄取任务的创建与更新

internal/domain/kb.go 文件末尾追加领域类型；internal/platform/kb/postgres_store.go 的 import 增加 "time"，文件末尾追加转换和写入方法；internal/platform/kb/service.go 的 Store 增加方法签名。 候选在独立 PostgreSQL 通过阶段、空值和同文档多次任务隔离验证，待学员保存。

```go
// internal/domain/kb.go
type KbIngestJob struct {
	ID         string     `json:"id"`
	KbID       string     `json:"kb_id"`
	DocID      string     `json:"doc_id"`
	Stage      string     `json:"stage"` // parse / chunk / embed / index / done
	Retries    int        `json:"retries"`
	Error      *string    `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// internal/platform/kb/postgres_store.go
func textFromStrPtr(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func tsFromPtr(p *time.Time) pgtype.Timestamptz {
	if p == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *p, Valid: true}
}

func (s *PostgresStore) CreateIngestJob(ctx context.Context, job *domain.KbIngestJob) error {
	id, err := uuid.Parse(job.ID)
	if err != nil {
		return fmt.Errorf("parse job id: %w", err)
	}
	kbID, err := uuid.Parse(job.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}
	docID, err := uuid.Parse(job.DocID)
	if err != nil {
		return fmt.Errorf("parse doc id: %w", err)
	}
	// SQL 显式插入 started_at，调用方未提供时间时在这里补齐。
	started := job.StartedAt
	if started.IsZero() {
		started = time.Now()
	}
	if err := s.q.CreateIngestJob(ctx, pgstore.CreateIngestJobParams{
		ID:         id,
		KbID:       kbID,
		DocID:      docID,
		Stage:      cmp.Or(job.Stage, "queued"),
		Retries:    int32(job.Retries),
		Error:      textFromStrPtr(job.Error),
		StartedAt:  started,
		FinishedAt: tsFromPtr(job.FinishedAt),
	}); err != nil {
		return fmt.Errorf("create ingest job: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpdateIngestJob(ctx context.Context, job *domain.KbIngestJob) error {
	// 同一篇文档可处理多次，这里用本次任务 ID 定位。
	id, err := uuid.Parse(job.ID)
	if err != nil {
		return fmt.Errorf("parse job id: %w", err)
	}
	if err := s.q.UpdateIngestJob(ctx, pgstore.UpdateIngestJobParams{
		ID:         id,
		Stage:      job.Stage,
		Retries:    int32(job.Retries),
		Error:      textFromStrPtr(job.Error),
		FinishedAt: tsFromPtr(job.FinishedAt),
	}); err != nil {
		return fmt.Errorf("update ingest job: %w", err)
	}
	return nil
}

// internal/platform/kb/service.go 的 Store 接口内
CreateIngestJob(ctx context.Context, job *domain.KbIngestJob) error
UpdateIngestJob(ctx context.Context, job *domain.KbIngestJob) error
```
