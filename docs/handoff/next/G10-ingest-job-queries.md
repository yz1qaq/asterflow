# 摄取任务 SQL

在 ListDocuments 查询末尾追加以下三条 SQL。 doc_id 指向稳定文档，id 标识一次 IngestDocument 执行；这次执行的各阶段更新同一行。 候选已经用固定版 sqlc 在临时副本生成并编译，待学员保存。

```sql
-- name: CreateIngestJob :exec
INSERT INTO kb_ingest_jobs (
    id, kb_id, doc_id, stage, retries, error, started_at, finished_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: UpdateIngestJob :exec
UPDATE kb_ingest_jobs
SET stage       = $2,
    retries     = $3,
    error       = $4,
    finished_at = $5
WHERE id = $1;

-- name: ListIngestJobs :many
SELECT *
FROM kb_ingest_jobs
WHERE kb_id = $1
ORDER BY started_at;
```
