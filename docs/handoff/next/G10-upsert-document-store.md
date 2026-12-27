# 保存文档记录

在 GetDocument 后追加方法，在 internal/platform/kb/service.go 的 Store 接口中追加签名。 待学员手写，临时副本用执行替身验证参数映射、默认值、可空时间与 SQL 执行错误。

```go
func (s *PostgresStore) UpsertDocument(ctx context.Context, doc *domain.KbDocument) error {
	id, err := uuid.Parse(doc.ID)
	if err != nil {
		return fmt.Errorf("parse document id: %w", err)
	}
	kbID, err := uuid.Parse(doc.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}

	// 文档刚进入 pending 时还没有完成时间，零值会写成 SQL NULL。
	var ingestedAt pgtype.Timestamptz
	if doc.IngestedAt != nil {
		ingestedAt = pgtype.Timestamptz{Time: *doc.IngestedAt, Valid: true}
	}

	err = s.q.UpsertDocument(ctx, pgstore.UpsertDocumentParams{
		ID:             id,
		KbID:           kbID,
		SourceType:     doc.SourceType,
		SourceUri:      doc.SourceURI,
		Hash:           doc.Hash,
		Classification: cmp.Or(doc.Classification, "internal"),
		Status:         cmp.Or(doc.Status, "pending"),
		IngestedAt:     ingestedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert document: %w", err)
	}
	return nil
}

// service.go 的 Store 接口内
UpsertDocument(ctx context.Context, doc *domain.KbDocument) error
```
