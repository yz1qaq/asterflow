# 分别查询关键词和向量命中的片段

在 kb.sql 末尾现有 SearchHybridChunks 的分号后追加两条独立查询，随后运行 make sqlc-generate。

固定 Final 的 pgvector 模式位于 runtime/retriever/mode.go。按既有 SQLC 约定拆出 SQL，数据库实际使用 ts_rank_cd 和余弦距离；Go 模式分派后续接入。

```sql
-- name: SearchKeywordChunks :many
-- 只返回命中查询词的片段，按 PostgreSQL 全文排名排序。
SELECT c.id AS chunk_id, c.doc_id, c.content,
       ts_rank_cd(c.tsv, plainto_tsquery('simple', sqlc.arg(query_text)::text))::float8 AS score
FROM kb_chunks AS c
WHERE c.kb_id = sqlc.arg(kb_id)::uuid
  AND c.tsv @@ plainto_tsquery('simple', sqlc.arg(query_text)::text)
ORDER BY score DESC, c.id
LIMIT sqlc.arg(top_k)::bigint;

-- name: SearchVectorChunks :many
-- score 越大越相似；按原始余弦距离升序，匹配 pgvector 的索引排序形式。
SELECT c.id AS chunk_id, c.doc_id, c.content,
       (1 - (c.embedding <=> sqlc.arg(query_vector)::text::vector))::float8 AS score
FROM kb_chunks AS c
WHERE c.kb_id = sqlc.arg(kb_id)::uuid
  AND c.embedding IS NOT NULL
ORDER BY c.embedding <=> sqlc.arg(query_vector)::text::vector
LIMIT sqlc.arg(top_k)::bigint;
```
