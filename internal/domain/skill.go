package domain

import "time"

// Skill 保存技能的身份和所属空间，同一技能的多个版本共用这个 ID。
type Skill struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// SkillVersion 保存某一版的声明与正文，发布时更新该版本的状态。
type SkillVersion struct {
	ID              string    `json:"id"`
	SkillID         string    `json:"skill_id"`
	Version         int       `json:"version"`
	FrontmatterJSON string    `json:"frontmatter_json"`
	BodyMD          string    `json:"body_md"`
	Status          string    `json:"status"`
	CreatedBy       string    `json:"created_by"`
	CreatedAt       time.Time `json:"created_at"`
}

// SkillSubscription 记录某个 Agent 订阅的具体技能版本。
type SkillSubscription struct {
	SkillID     string    `json:"skill_id"`
	VersionID   string    `json:"version_id"`
	AgentID     string    `json:"agent_id,omitempty"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// SkillTriggerInput 是运行时交给审计服务的一次技能触发信息。
type SkillTriggerInput struct {
	WorkspaceID    string
	ConversationID string
	SkillVersionID string
	SkillName      string
	Source         string // user 表示用户点名，model 表示模型自主选择。
}
