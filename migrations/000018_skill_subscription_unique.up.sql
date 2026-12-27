-- 同一 Agent 对同一技能的同一版本只能有一条订阅。
ALTER TABLE skill_subscriptions
    ADD CONSTRAINT skill_subscriptions_agent_skill_version_key
    UNIQUE (agent_id, skill_id, version_id);