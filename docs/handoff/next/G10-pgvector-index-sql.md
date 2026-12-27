# 整篇文档替换索引所需 SQL

在 ListIngestJobs 查询之后追加三条 SQL，再运行 make sqlc-generate。 保持 Final 的整篇替换与事务机制。在父文档行上加 FOR UPDATE，并按 kb_id 和 doc_id 限定，防止同一文档并发重建时混入两批片段。 临时生成包与隔离 PG 验证 3→2 替换、第二条向量维数错误时完整回滚、错误 kb_id 查不到父行。待学员保存。

```sql
-- name: LockDocumentForIndex :one
SELECT id
FROM kb_documents
WHERE kb_id = $1 AND id = $2
FOR UPDATE;

-- name: DeleteDocumentChunks :exec
DELETE FROM kb_chunks
WHERE kb_id = $1 AND doc_id = $2;

-- name: InsertDocumentChunk :exec
INSERT INTO kb_chunks (id, kb_id, doc_id, ordinal, content, embedding, classification)
VALUES (
    gen_random_uuid(), sqlc.arg(kb_id), sqlc.arg(doc_id),
    sqlc.arg(ordinal), sqlc.arg(content), sqlc.arg(embedding_text)::text::vector,
    'internal'
);
```
