-- name: InsertSkillTrigger :exec
INSERT INTO skill_triggers (
    id, workspace_id, conversation_id, skill_version_id,
    skill_name, source, success, triggered_at
)
VALUES ($1, $2, $3, $4, $5, $6, true, now());