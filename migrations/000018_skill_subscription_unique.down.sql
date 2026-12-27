-- 回退时只移除唯一约束，保留已有订阅。
ALTER TABLE skill_subscriptions
    DROP CONSTRAINT skill_subscriptions_agent_skill_version_key;