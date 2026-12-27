# 知识库文档查询

学员在 internal/infrastructure/postgres/queries/kb.sql 末尾追加，运行 make sqlc-generate。三条 SQL 已在临时目录通过项目固定版本 sqlc 的生成验证，待学员保存。

```sql
-- name: GetDocument :one
SELECT *
FROM kb_documents
WHERE id = $1
LIMIT 1;

-- name: UpsertDocument :exec
INSERT INTO kb_documents (
    id, kb_id, source_type, source_uri, hash,
    classification, status, ingested_at, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT (id) DO UPDATE
SET source_type    = EXCLUDED.source_type,
    source_uri     = EXCLUDED.source_uri,
    hash           = EXCLUDED.hash,
    classification = EXCLUDED.classification,
    status         = EXCLUDED.status,
    ingested_at    = EXCLUDED.ingested_at;

-- name: ListDocuments :many
SELECT *
FROM kb_documents
WHERE kb_id = $1
ORDER BY created_at;
```
