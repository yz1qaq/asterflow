# 查询知识库文档列表

在 UpsertDocument 后添加列表方法，在 service.go 的 Store 接口添加签名，并在 ListConnectors 方法后添加 Service.ListDocuments。 候选经过临时副本查询替身验证空列表、单行转换、非法 ID 和查询失败。

```go
func (s *PostgresStore) ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	rows, err := s.q.ListDocuments(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}

	// 逐行转换为业务对象。没有记录时也返回空切片，JSON 会编码成 []。
	docs := make([]*domain.KbDocument, 0, len(rows))
	for _, row := range rows {
		docs = append(docs, docFromRow(row))
	}
	return docs, nil
}

// service.go 的 Store 接口内
ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error)

// service.go 的 ListConnectors 方法后
func (s *Service) ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error) {
	return s.store.ListDocuments(ctx, kbID)
}
```
