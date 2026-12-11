# G10 Markdown 来源配置

在 internal/domain/kb.go 的 KnowledgeBase 后追加 ConnectorInstance，在 internal/infrastructure/postgres/queries/kb.sql 的 ListKBs 后追加 UpsertConnector 和 ListConnectors。按固定 Final 保留来源实例 ID 作为冲突键。AddMarkdownFolder 通过 Store 保存配置，SyncMarkdownFolderAllowed 另行校验目录并扫描。下一步对接 PostgresStore。

```go
// ConnectorInstance 保存某个知识库的一处资料来源。
type ConnectorInstance struct {
	ID            string     `json:"id"`
	KbID          string     `json:"kb_id"`
	ConnectorKind string     `json:"connector_kind"`
	ConfigJSON    string     `json:"config_json"`
	Cursor        string     `json:"cursor"`
	LastSyncAt    *time.Time `json:"last_sync_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}
```

```sql
-- name: UpsertConnector :exec
INSERT INTO connector_instances (
    id, kb_id, connector_kind, config_json, cursor, last_sync_at, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (id) DO UPDATE
SET connector_kind = EXCLUDED.connector_kind,
    config_json    = EXCLUDED.config_json,
    cursor         = EXCLUDED.cursor,
    last_sync_at   = EXCLUDED.last_sync_at;

-- name: ListConnectors :many
SELECT *
FROM connector_instances
WHERE kb_id = $1
ORDER BY created_at;
```

仓库根目录运行 make sqlc-generate，再用固定工具链测试 ./internal/domain ./internal/infrastructure/postgres/sqlc。候选已通过临时副本生成和编译，隔离 PG 回滚事务验证更新同一 ID 只有一行、另一个知识库查询为空。正式源码待学员保存。
