# G10 文档与摄取任务

000014 已保存。000015 为学员手写候选。在独立 PG schema 的回滚事务内，先执行已保存的 000014，再执行本候选，模拟一篇文档关联两次任务、删除文档级联清除任务，并逆序回退两版。

## migrations/000015_kb_documents_jobs.up.sql

```sql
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
```

## migrations/000015_kb_documents_jobs.down.sql

```sql
DROP TABLE kb_ingest_jobs;
DROP TABLE kb_documents;
```
