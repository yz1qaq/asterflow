# 查询知识库摄取任务

在 UpdateIngestJob 后追加行转换和查询方法。在同包 service.go 中为 Store 与 Service 补充列表方法。 候选在临时副本验证编译、失败与完成记录的可空字段还原、非法知识库 ID。待学员保存。

```go
func ingestJobFromRow(row pgstore.KbIngestJob) *domain.KbIngestJob {
	job := &domain.KbIngestJob{
		ID:        row.ID.String(),
		KbID:      row.KbID.String(),
		DocID:     row.DocID.String(),
		Stage:     row.Stage,
		Retries:   int(row.Retries),
		StartedAt: row.StartedAt,
	}

	// 分别恢复两个可空字段，保留数据库中 NULL 的含义。
	if row.Error.Valid {
		job.Error = &row.Error.String
	}
	if row.FinishedAt.Valid {
		job.FinishedAt = &row.FinishedAt.Time
	}
	return job
}

func (s *PostgresStore) ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}
	rows, err := s.q.ListIngestJobs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list ingest jobs: %w", err)
	}

	// 保留 SQL 按 started_at 返回的顺序；没有任务时返回空列表。
	jobs := make([]*domain.KbIngestJob, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, ingestJobFromRow(row))
	}
	return jobs, nil
}

// service.go 的 Store 接口内
ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error)

// service.go 的 ListDocuments 方法后
func (s *Service) ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error) {
	return s.store.ListIngestJobs(ctx, kbID)
}
```
