# G10 文档分块与检索索引

000015 已保存、已在隔离 PostgreSQL 实际执行并回退。000016 由学员手写。固定 Final 的 IngestDocument 组装 Ordinal、Content、Embedding，PgvectorRetriever.Index 在事务内替换文档旧片段，Search 使用全文和向量两路召回。教学拆分沿用 Final 表、维数和索引。

## migrations/000016_kb_chunks.up.sql

```sql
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

CREATE INDEX kb_chunks_embedding_hnsw ON kb_chunks USING hnsw (embedding vector_cosine_ops);
CREATE INDEX kb_chunks_tsv_gin ON kb_chunks USING gin (tsv);
CREATE INDEX kb_chunks_kb_doc ON kb_chunks (kb_id, doc_id);
```

## migrations/000016_kb_chunks.down.sql

```sql
-- 表上的索引会随表删除，数据库中共享的 vector 扩展保留。
DROP TABLE kb_chunks;
```

独立 schema 回滚事务中，已保存的 000014、000015 加候选 000016 顺序执行成功，两片段全文和指定测试向量各命中预期片段，删除文档后片段数为零，逆序回退成功。未调用模型。
