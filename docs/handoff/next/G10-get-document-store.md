# 查询旧文档记录

待学员手写。分别追加到 internal/domain/kb.go、internal/platform/kb/postgres_store.go 末尾，并在 internal/platform/kb/service.go 的 Store 接口中加入方法签名。 候选在临时副本用 pgx.Row 替身验证了命中、查无记录和其他错误。

```go
// internal/domain/kb.go
// KbDocument 保存一篇来源文档在知识库中的同步记录。
type KbDocument struct {
	ID             string     `json:"id"`
	KbID           string     `json:"kb_id"`
	SourceType     string     `json:"source_type"`
	SourceURI      string     `json:"source_uri"`
	Hash           string     `json:"hash"`
	Classification string     `json:"classification"`
	Status         string     `json:"status"`
	IngestedAt     *time.Time `json:"ingested_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// internal/platform/kb/postgres_store.go
func docFromRow(row pgstore.KbDocument) *domain.KbDocument {
	doc := &domain.KbDocument{
		ID:             row.ID.String(),
		KbID:           row.KbID.String(),
		SourceType:     row.SourceType,
		SourceURI:      row.SourceUri,
		Hash:           row.Hash,
		Classification: row.Classification,
		Status:         row.Status,
		CreatedAt:      row.CreatedAt,
	}

	// 数据库为 NULL 时保留 nil，表示尚无摄取时间。
	if row.IngestedAt.Valid {
		doc.IngestedAt = &row.IngestedAt.Time
	}
	return doc
}

func (s *PostgresStore) GetDocument(ctx context.Context, docID string) (*domain.KbDocument, error) {
	id, err := uuid.Parse(docID)
	if err != nil {
		return nil, fmt.Errorf("parse document id: %w", err)
	}

	row, err := s.q.GetDocument(ctx, id)
	// 首次同步时没有旧记录，调用方可以继续读取来源文件。
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	return docFromRow(row), nil
}

// internal/platform/kb/service.go 的 Store 接口内
GetDocument(ctx context.Context, docID string) (*domain.KbDocument, error)
```
