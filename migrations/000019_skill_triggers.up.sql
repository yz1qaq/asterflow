-- 每次成功加载技能记一行，同一会话可多次触发同一版本。
CREATE TABLE skill_triggers (
    id               UUID PRIMARY KEY,
    conversation_id  UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    skill_version_id UUID NOT NULL,
    triggered_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    success          BOOLEAN NOT NULL DEFAULT true,
    workspace_id     TEXT NOT NULL,
    skill_name       TEXT NOT NULL DEFAULT '',
    source           TEXT NOT NULL DEFAULT 'model',

    CONSTRAINT skill_trigger_source_valid
        CHECK (source IN ('model', 'user'))
);

-- 支持按工作空间从新到旧查看触发记录。
CREATE INDEX skill_triggers_workspace_created
    ON skill_triggers (workspace_id, triggered_at DESC);
