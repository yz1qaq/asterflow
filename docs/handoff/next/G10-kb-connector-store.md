# G10 来源配置的存取

已确认学员保存 ConnectorInstance 及生成的 sqlc 方法。本轮在 internal/platform/kb/postgres_store.go 导入 github.com/jackc/pgx/v5/pgtype，追加以下代码。在 service.go 的 Store 接口增加 UpsertConnector(ctx context.Context, c *domain.ConnectorInstance) error 和 ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error)。临时 overlay 经独立 PostgreSQL 验证，覆盖空时间读回、同一来源更新时间、按知识库筛选以及非法 UUID。正式实现待保存。下一步接 AddMarkdownFolder 和读取来源的服务方法。

```go
func (s *PostgresStore) UpsertConnector(ctx context.Context, c *domain.ConnectorInstance) error {
	id, err := uuid.Parse(c.ID)
	if err != nil {
		return fmt.Errorf("parse connector id: %w", err)
	}
	kbID, err := uuid.Parse(c.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}

	// 没有同步时间时保留零值，pgx 会把它写成 SQL NULL。
	var lastSync pgtype.Timestamptz
	if c.LastSyncAt != nil {
		lastSync = pgtype.Timestamptz{Time: *c.LastSyncAt, Valid: true}
	}
	err = s.q.UpsertConnector(ctx, pgstore.UpsertConnectorParams{
		ID:            id,
		KbID:          kbID,
		ConnectorKind: c.ConnectorKind,
		ConfigJson:    cmp.Or(c.ConfigJSON, "{}"),
		Cursor:        c.Cursor,
		LastSyncAt:    lastSync,
	})
	if err != nil {
		return fmt.Errorf("upsert connector: %w", err)
	}
	return nil
}

func connectorFromRow(row pgstore.ConnectorInstance) *domain.ConnectorInstance {
	c := &domain.ConnectorInstance{
		ID:            row.ID.String(),
		KbID:          row.KbID.String(),
		ConnectorKind: row.ConnectorKind,
		ConfigJSON:    row.ConfigJson,
		Cursor:        row.Cursor,
		CreatedAt:     row.CreatedAt,
	}
	// 只有数据库里有时间，业务对象才携带 last_sync_at。
	if row.LastSyncAt.Valid {
		c.LastSyncAt = &row.LastSyncAt.Time
	}
	return c
}

func (s *PostgresStore) ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}
	rows, err := s.q.ListConnectors(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list connectors: %w", err)
	}

	// 没有绑定来源时返回空列表，HTTP 层可直接编码为 []。
	items := make([]*domain.ConnectorInstance, 0, len(rows))
	for _, row := range rows {
		items = append(items, connectorFromRow(row))
	}
	return items, nil
}
```
