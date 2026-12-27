-- 每行代表知识库里的一篇来源文档。
CREATE TABLE kb_documents (
    id             UUID PRIMARY KEY,
    kb_id          UUID NOT NULL REFERENCES kbs(id) ON DELETE CASCADE,
    source_type    TEXT NOT NULL DEFAULT '',
    source_uri     TEXT NOT NULL DEFAULT '',
    hash           TEXT NOT NULL DEFAULT '',
    classification TEXT NOT NULL DEFAULT 'internal',
    status         TEXT NOT NULL DEFAULT 'pending',
    ingested_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX kb_documents_kb ON kb_documents (kb_id);

-- 每行记录一次文档处理过程。同一篇文档可以有多次处理记录。
CREATE TABLE kb_ingest_jobs (
    id          UUID PRIMARY KEY,
    kb_id       UUID NOT NULL REFERENCES kbs(id) ON DELETE CASCADE,
    doc_id      UUID NOT NULL REFERENCES kb_documents(id) ON DELETE CASCADE,
    stage       TEXT NOT NULL DEFAULT 'queued',
    retries     INT NOT NULL DEFAULT 0,
    error       TEXT,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);

CREATE INDEX kb_ingest_jobs_kb ON kb_ingest_jobs (kb_id);