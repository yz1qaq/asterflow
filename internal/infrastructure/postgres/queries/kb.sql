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


-- name: LockDocumentForIndex :one
SELECT hash
FROM kb_documents
WHERE kb_id = $1 AND id = $2
FOR UPDATE;


-- name: MarkDocumentIndexed :exec
UPDATE kb_documents
SET status = 'processed', ingested_at = now()
WHERE id = $1;

-- name: MarkDocumentIngestFailed :exec
UPDATE kb_documents
SET status = 'error'
WHERE id = $1 AND hash = $2 AND status <> 'processed';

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



-- name: SearchHybridChunks :many
WITH lexical AS (
    SELECT c.id, row_number() OVER (
        ORDER BY ts_rank_cd(c.tsv, plainto_tsquery('simple', sqlc.arg(query_text)::text)) DESC, c.id
    ) AS rk
    FROM kb_chunks AS c
    WHERE c.kb_id = sqlc.arg(kb_id)::uuid
      AND c.tsv @@ plainto_tsquery('simple', sqlc.arg(query_text)::text)
    ORDER BY rk
    LIMIT 50
), semantic AS (
    SELECT c.id, row_number() OVER (
        ORDER BY c.embedding <=> sqlc.arg(query_vector)::text::vector
    ) AS rk
    FROM kb_chunks AS c
    WHERE c.kb_id = sqlc.arg(kb_id)::uuid AND c.embedding IS NOT NULL
    ORDER BY c.embedding <=> sqlc.arg(query_vector)::text::vector
    LIMIT 50
), ranks AS (
    SELECT id, rk FROM lexical
    UNION ALL
    SELECT id, rk FROM semantic
), fused AS (
    SELECT ranks.id, sum(1.0 / (60.0 + ranks.rk))::float8 AS score
    FROM ranks
    GROUP BY ranks.id
)
SELECT c.id AS chunk_id, c.doc_id, c.content, fused.score::float8 AS score
FROM fused JOIN kb_chunks AS c ON c.id = fused.id
ORDER BY fused.score DESC, c.id
LIMIT sqlc.arg(top_k)::bigint;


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