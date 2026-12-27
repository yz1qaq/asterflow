-- 一个工作空间可以有多个知识库。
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

-- 支持按工作空间列出知识库，并按名称排序。
CREATE INDEX kbs_workspace ON kbs (workspace_id, name);

-- 一个知识库可以绑定多个来源，每个来源单独保存配置。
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