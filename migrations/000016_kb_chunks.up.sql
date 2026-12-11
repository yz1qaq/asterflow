CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE kb_chunks (
    id             UUID PRIMARY KEY,
    kb_id          UUID NOT NULL REFERENCES kbs(id) ON DELETE CASCADE,
    doc_id         UUID NOT NULL REFERENCES kb_documents(id) ON DELETE CASCADE,
    ordinal        INT NOT NULL DEFAULT 0,
    content        TEXT NOT NULL,
    embedding      vector(1536),

    -- PostgreSQL 根据正文生成全文检索列，写入方只需要提供 content。
    tsv            tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED,

    classification TEXT NOT NULL DEFAULT 'internal',
    metadata       JSONB NOT NULL DEFAULT '{}',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX kb_chunks_embedding_hnsw
    ON kb_chunks USING hnsw (embedding vector_cosine_ops);

CREATE INDEX kb_chunks_tsv_gin
    ON kb_chunks USING gin (tsv);

CREATE INDEX kb_chunks_kb_doc
    ON kb_chunks (kb_id, doc_id);