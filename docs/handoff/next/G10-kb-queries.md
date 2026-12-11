# G10 知识库创建和读取

000016 已保存，已在独立 PostgreSQL schema 中实际执行与回退。学员接下来新建 internal/infrastructure/postgres/queries/kb.sql，保存下面三条查询。

```sql
-- name: CreateKB :one
INSERT INTO kbs (
    id, workspace_id, name, chunking_config, embedding_model, status, created_by,
    created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())
RETURNING *;

-- name: GetKB :one
SELECT *
FROM kbs
WHERE id = $1
LIMIT 1;

-- name: ListKBs :many
SELECT *
FROM kbs
WHERE workspace_id = $1
ORDER BY created_at;
```

在仓库根目录运行 make sqlc-generate，按固定 Final 引入 github.com/pgvector/pgvector-go@v0.2.2，运行 go mod tidy 和 go test -mod=readonly ./internal/infrastructure/postgres/sqlc。临时副本已验证生成和编译，隔离 PG 验证了按 ID 读取，以及不同空间分别返回一行和零行。正式查询与生成文件待学员保存。
