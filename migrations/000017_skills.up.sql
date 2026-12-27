CREATE TABLE skills (
    id           UUID PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name         TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    created_by   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX skills_workspace_name ON skills (workspace_id, name);

CREATE TABLE skill_versions (
    id               UUID PRIMARY KEY,
    skill_id         UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    version          INT NOT NULL,
    frontmatter_json TEXT NOT NULL DEFAULT '{}',
    body_md          TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'draft',
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (skill_id, version)
);
CREATE INDEX skill_versions_skill_ver ON skill_versions (skill_id, version DESC);

CREATE TABLE skill_subscriptions (
    id           BIGSERIAL PRIMARY KEY,
    skill_id     UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    version_id   UUID NOT NULL REFERENCES skill_versions(id) ON DELETE CASCADE,
    agent_id     TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX skill_subscriptions_agent ON skill_subscriptions (agent_id);
