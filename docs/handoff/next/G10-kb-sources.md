# G10 · ENG-022 知识库和来源

本轮由学员在 migrations/ 手写 000014_kb_sources.up.sql 和 000014_kb_sources.down.sql。正式迁移待保存和验收。以下 SQL 在独立 PostgreSQL schema 的回滚事务中验证过，关联查询返回售后手册及目录，删除库后来源数量为 0。

固定 Final 的 CreateKB 创建知识库元数据，AddMarkdownFolder 将 rootPath 写进来源配置。SyncMarkdownFolder 也可以直接接收路径。单独添加来源不会扫描目录。下一步学习文档身份与摄取任务。

## 000014_kb_sources.up.sql

```sql
CREATE TABLE kbs (
    id              UUID PRIMARY KEY,
    workspace_id    TEXT NOT NULL,
    name            TEXT NOT NULL,
    chunking_config TEXT NOT NULL DEFAULT '{}',
    embedding_model TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'active',
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX kbs_workspace ON kbs (workspace_id, name);

CREATE TABLE connector_instances (
    id             UUID PRIMARY KEY,
    kb_id          UUID NOT NULL REFERENCES kbs(id) ON DELETE CASCADE,
    connector_kind TEXT NOT NULL,
    config_json    TEXT NOT NULL DEFAULT '{}',
    cursor         TEXT NOT NULL DEFAULT '',
    last_sync_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX connector_instances_kb ON connector_instances (kb_id);
```

## 000014_kb_sources.down.sql

```sql
DROP TABLE connector_instances;
DROP TABLE kbs;
```
