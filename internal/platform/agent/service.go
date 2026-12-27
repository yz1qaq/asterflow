package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
	"github.com/yz1qaq/asterflow/internal/runtime/engine"
	"github.com/yz1qaq/asterflow/internal/runtime/skillrunner"
)

var ErrInvalidArgument = errors.New("invalid agent argument")
var ErrKBNotVisible = errors.New("knowledge base not visible in workspace")

// PromptVersionChecker verifies a pinned prompt version is visible in the workspace.
type PromptVersionChecker interface {
	EnsureVersion(ctx context.Context, workspaceID, versionID string) error
	EnsurePrompt(ctx context.Context, workspaceID, promptID string) error
}

// ModelProfileVersionChecker verifies a pinned model profile version is visible in the workspace.
type ModelProfileVersionChecker interface {
	ValidateProfileVersion(ctx context.Context, workspaceID, versionID string) error
}

type ToolVersionResolver interface {
	ResolvePublishedToolVersionID(ctx context.Context, workspaceID, toolID string) (string, error)
	GetToolMeta(ctx context.Context, ToolID string) (*domain.Tool, error)
}

type KBResolver interface {
	KBExists(ctx context.Context, workspaceID, kbID string) (bool, error)
}

// SkillResolver 按快照指定的技能版本读取配置。
type SkillResolver interface {
	GetSpec(ctx context.Context, versionID string) (*skill.Spec, error)
}

type Store interface {
	CreateAgentWithInitialVersion(context.Context, *domain.Agent, *domain.AgentVersion) error
	AppendAgentVersion(context.Context, string, *domain.AgentVersion) error
	AppendAgentVersionAndBindDev(context.Context, string, string, *domain.AgentVersion) error
	GetAgent(context.Context, string, string) (*domain.Agent, error)
	DeleteAgent(ctx context.Context, workspaceID, agentID string) error
	ListAgents(context.Context, string) ([]*domain.Agent, error)
	GetAgentVersion(context.Context, string, string) (*domain.AgentVersion, error)
	ListAgentVersions(context.Context, string, string) ([]*domain.AgentVersion, error)
	GetAgentEnv(context.Context, string, string, string) (*EnvBinding, error)
	ListAgentEnvs(context.Context, string, string) ([]*EnvBinding, error)
	SetAgentEnv(context.Context, string, string, string, string) error
}

type Service struct {
	store   Store
	prompts PromptVersionChecker
	models  ModelProfileVersionChecker
	tools   ToolVersionResolver
	kbs     KBResolver
	skills  SkillResolver
}

func NewService(store Store, prompts PromptVersionChecker, models ModelProfileVersionChecker) *Service {
	return &Service{store: store, prompts: prompts, models: models}
}

type VersionInput struct {
	SystemPrompt          string                  `json:"system_prompt"`
	SystemPromptID        string                  `json:"system_prompt_id"`
	SystemPromptVersionID string                  `json:"system_prompt_version_id"`
	UserPromptID          string                  `json:"user_prompt_id"`
	UserPromptVersionID   string                  `json:"user_prompt_version_id"`
	PromptEnv             string                  `json:"prompt_env"`
	ModelProfileVersionID string                  `json:"model_profile_version_id"`
	GenerationConfig      domain.GenerationConfig `json:"generation_config"`
	ToolIDs               []string                `json:"tool_ids"`
	KBIDs                 []string                `json:"kb_ids"`
	SkillVersionIDs       []string                `json:"skill_version_ids"`
	AllowNetwork          *bool                   `json:"allow_network,omitempty"`
	MaxSteps              int                     `json:"max_steps"`
}

type CreateAgentRequest struct {
	WorkspaceID string `json:"-"`
	CreatedBy   string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Template    string `json:"template"`
	VersionInput
}

func (s *Service) ConfigureToolResolver(tools ToolVersionResolver) {
	s.tools = tools
}

func (s *Service) ConfigureKBResolver(kbs KBResolver) {
	s.kbs = kbs
}

func (s *Service) ConfigureSkillResolver(skills SkillResolver) {
	// 启动时保存解析器，构建或恢复快照时再按版本读取技能。
	s.skills = skills
}

func (s *Service) buildSnapshot(ctx context.Context, workspaceID, agentID string, in VersionInput) (string, error) {
	system := strings.TrimSpace(in.SystemPrompt)
	systemID := strings.TrimSpace(in.SystemPromptID)
	systemVersion := strings.TrimSpace(in.SystemPromptVersionID)
	userID := strings.TrimSpace(in.UserPromptID)
	userVersion := strings.TrimSpace(in.UserPromptVersionID)
	modelVersion := strings.TrimSpace(in.ModelProfileVersionID)
	env := strings.TrimSpace(in.PromptEnv)
	if env == "" {
		env = "dev"
	}

	modes := 0
	for _, value := range []string{system, systemID, systemVersion} {
		if value != "" {
			modes++
		}
	}
	if modes > 1 {
		return "", fmt.Errorf("%w: provide only one of system_prompt, system_prompt_id or system_prompt_version_id", ErrInvalidArgument)
	}
	if userID != "" && userVersion != "" {
		return "", fmt.Errorf("%w: provide user_prompt_id or user_prompt_version_id, not both", ErrInvalidArgument)
	}
	if s.prompts == nil && (systemID != "" || systemVersion != "" || userID != "" || userVersion != "") {
		return "", fmt.Errorf("prompt resolver is not configured")
	}
	if systemID != "" {
		if err := s.prompts.EnsurePrompt(ctx, workspaceID, systemID); err != nil {
			return "", err
		}
	}
	if systemVersion != "" {
		if err := s.prompts.EnsureVersion(ctx, workspaceID, systemVersion); err != nil {
			return "", err
		}
	}
	if userID != "" {
		if err := s.prompts.EnsurePrompt(ctx, workspaceID, userID); err != nil {
			return "", err
		}
	}
	if userVersion != "" {
		if err := s.prompts.EnsureVersion(ctx, workspaceID, userVersion); err != nil {
			return "", err
		}
	}
	if modelVersion != "" {
		if s.models == nil {
			return "", fmt.Errorf("model resolver is not configured")
		}
		if err := s.models.ValidateProfileVersion(ctx, workspaceID, modelVersion); err != nil {
			return "", err
		}
	}
	toolIDs, toolVersionIDs, err := s.resolveSnapshotTools(ctx, workspaceID, in.ToolIDs)
	if err != nil {
		return "", err
	}

	kbIDs, err := s.resolveSnapshotKBs(ctx, workspaceID, in.KBIDs)
	if err != nil {
		return "", err
	}

	allowNetwork := true
	if in.AllowNetwork != nil {
		allowNetwork = *in.AllowNetwork
	}

	skillVersionIDs, err := s.resolveSnapshotSkills(ctx, workspaceID, in.SkillVersionIDs, toolIDs, kbIDs, allowNetwork)
	if err != nil {
		return "", err
	}

	encoded, err := json.Marshal(domain.AgentSnapshot{
		ID:                    agentID,
		SystemPrompt:          system,
		SystemPromptID:        systemID,
		SystemPromptVersionID: systemVersion,
		UserPromptID:          userID,
		UserPromptVersionID:   userVersion,
		PromptEnv:             env,
		ModelProfileVersionID: modelVersion,
		GenerationConfig:      in.GenerationConfig,
		ToolIDs:               toolIDs,
		ToolVersionIDs:        toolVersionIDs,
		KBIDs:                 kbIDs,
		SkillVersionIDs:       skillVersionIDs,
		AllowNetwork:          allowNetwork,
		NetworkPolicySet:      true,
		MaxSteps:              domain.EffectiveMaxSteps(in.MaxSteps),
	})
	if err != nil {
		return "", fmt.Errorf("marshal agent snapshot: %w", err)
	}
	return string(encoded), nil
}

func (s *Service) CreateAgent(ctx context.Context, req CreateAgentRequest) (*domain.Agent, *domain.AgentVersion, error) {
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	name := strings.TrimSpace(req.Name)
	if workspaceID == "" || name == "" {
		return nil, nil, fmt.Errorf("%w: workspace_id and name are required", ErrInvalidArgument)
	}
	agentID := uuid.NewString()
	snapshot, err := s.buildSnapshot(ctx, workspaceID, agentID, req.VersionInput)
	if err != nil {
		return nil, nil, err
	}
	created := &domain.Agent{
		ID:          agentID,
		WorkspaceID: workspaceID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Template:    strings.TrimSpace(req.Template),
		CreatedBy:   req.CreatedBy,
	}
	version := &domain.AgentVersion{
		ID:           uuid.NewString(),
		AgentID:      agentID,
		SnapshotJSON: snapshot,
		CreatedBy:    req.CreatedBy,
	}
	if err := s.store.CreateAgentWithInitialVersion(ctx, created, version); err != nil {
		return nil, nil, err
	}
	return created, version, nil
}

func (s *Service) AppendVersion(
	ctx context.Context, workspaceID, agentID string, in VersionInput, createdBy string,
) (*domain.AgentVersion, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	if _, err := s.store.GetAgent(ctx, workspaceID, id.String()); err != nil {
		return nil, err
	}
	snapshot, err := s.buildSnapshot(ctx, workspaceID, id.String(), in)
	if err != nil {
		return nil, err
	}
	version := &domain.AgentVersion{
		ID:           uuid.NewString(),
		AgentID:      id.String(),
		SnapshotJSON: snapshot,
		CreatedBy:    createdBy,
	}
	if err := s.store.AppendAgentVersion(ctx, workspaceID, version); err != nil {
		return nil, err
	}
	return version, nil
}

// 基于dev 当前配置追加一个技能版本
func (s *Service) AttachSkillVersion(ctx context.Context, workspaceID, agentID, skillVersionID, actor string) (*domain.AgentVersion, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	id, err := uuid.Parse(strings.TrimSpace(skillVersionID))
	if err != nil {
		return nil, fmt.Errorf(
			"%w: skill_version_id must be a UUID",
			ErrInvalidArgument,
		)
	}
	// 获取 dev 环境当前指向的 Agent 版本。
	dev, err := s.GetEnvBinding(
		ctx, workspaceID, agentID, "dev",
	)
	if err != nil {
		return nil, err
	}
	// 获取完整版本记录，并检查工作空间和 Agent 归属。
	base, err := s.GetOwnedVersion(
		ctx, workspaceID, agentID, dev.VersionID,
	)
	if err != nil {
		return nil, err
	}

	// 将旧版本快照解析为独立的 Go 对象。
	var snap domain.AgentSnapshot
	if err := json.Unmarshal(
		[]byte(base.SnapshotJSON), &snap,
	); err != nil {
		return nil, fmt.Errorf("decode agent snapshot: %w", err)
	}

	// 已经绑定相同技能版本时，直接返回原版本。
	vid := id.String()

	for _, existing := range snap.SkillVersionIDs {
		if existing == vid {
			return base, nil
		}
	}

	// 重新检查知识库是否仍然属于当前工作空间。
	snap.KBIDs, err = s.resolveSnapshotKBs(
		ctx, workspaceID, snap.KBIDs,
	)
	if err != nil {
		return nil, err
	}

	// 兼容旧快照，未设置联网策略时默认允许联网。
	allowNetwork := !snap.NetworkPolicySet || snap.AllowNetwork

	// 在原有技能版本列表中追加新技能版本。
	requested := append(snap.SkillVersionIDs, vid)

	// 校验所有技能的发布状态、空间归属和权限依赖。
	snap.SkillVersionIDs, err = s.resolveSnapshotSkills(
		ctx,
		workspaceID,
		requested,
		snap.ToolIDs,
		snap.KBIDs,
		allowNetwork,
	)
	if err != nil {
		return nil, err
	}

	// 将修改后的快照重新序列化。
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("marshal agent snapshot: %w", err)
	}

	// 构建新的 Agent 版本对象。
	next := &domain.AgentVersion{
		ID:           uuid.NewString(),
		AgentID:      base.AgentID,
		SnapshotJSON: string(raw),
		CreatedBy:    actor,
	}

	// base.ID 是读取时的 dev 版本。
	// Store 会在获取行锁后再次核对。
	if err := s.store.AppendAgentVersionAndBindDev(
		ctx, workspaceID, base.ID, next,
	); err != nil {
		return nil, err
	}

	return next, nil

}

func (s *Service) Delete(ctx context.Context, workspaceID, agentID string) error {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace_id is required", ErrInvalidArgument)
	}
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	return s.store.DeleteAgent(ctx, workspaceID, id.String())
}

func (s *Service) GetAgent(ctx context.Context, workspaceID, agentID string) (*domain.Agent, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	return s.store.GetAgent(ctx, workspaceID, id.String())
}

func (s *Service) ListAgents(ctx context.Context, workspaceID string) ([]*domain.Agent, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace_id is required", ErrInvalidArgument)
	}
	return s.store.ListAgents(ctx, workspaceID)
}

func (s *Service) ListVersions(ctx context.Context, workspaceID, agentID string) ([]*domain.AgentVersion, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	if _, err := s.store.GetAgent(ctx, workspaceID, id.String()); err != nil {
		return nil, err
	}
	return s.store.ListAgentVersions(ctx, workspaceID, id.String())
}

func (s *Service) ListEnvBindings(ctx context.Context, workspaceID, agentID string) ([]*EnvBinding, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	if _, err := s.store.GetAgent(ctx, workspaceID, id.String()); err != nil {
		return nil, err
	}
	return s.store.ListAgentEnvs(ctx, workspaceID, id.String())
}

func (s *Service) Promote(ctx context.Context, workspaceID, agentID, env, versionID string) error {
	workspaceID, env = strings.TrimSpace(workspaceID), strings.TrimSpace(env)
	if workspaceID == "" || env == "" {
		return fmt.Errorf("%w: workspace_id and env are required", ErrInvalidArgument)
	}
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	vid, err := uuid.Parse(strings.TrimSpace(versionID))
	if err != nil {
		return fmt.Errorf("%w: version_id must be a UUID", ErrInvalidArgument)
	}
	return s.store.SetAgentEnv(ctx, workspaceID, id.String(), env, vid.String())
}

func (s *Service) GetEnvBinding(ctx context.Context, workspaceID, agentID, env string) (*EnvBinding, error) {
	workspaceID, env = strings.TrimSpace(workspaceID), strings.TrimSpace(env)
	if workspaceID == "" || env == "" {
		return nil, fmt.Errorf("%w: workspace_id and env are required", ErrInvalidArgument)
	}
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	return s.store.GetAgentEnv(ctx, workspaceID, id.String(), env)
}

// GetOwnedVersion returns the version only when it belongs to the given agent in
// this workspace; otherwise it reports ErrAgentVersionNotFound.
func (s *Service) GetOwnedVersion(ctx context.Context, workspaceID, agentID, versionID string) (*domain.AgentVersion, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace_id is required", ErrInvalidArgument)
	}
	id, err := uuid.Parse(strings.TrimSpace(agentID))
	if err != nil {
		return nil, fmt.Errorf("%w: agent_id must be a UUID", ErrInvalidArgument)
	}
	version, err := s.store.GetAgentVersion(ctx, workspaceID, strings.TrimSpace(versionID))
	if err != nil {
		return nil, err
	}
	if version.AgentID != id.String() {
		return nil, ErrAgentVersionNotFound
	}
	return version, nil
}

// GetRuntimeSnapshot 按会话固定的 Agent 版本恢复知识库、网络策略和技能。
func (s *Service) GetRuntimeSnapshot(ctx context.Context, workspaceID, agentID, versionID string) (engine.AgentSnapshot, error) {

	version, err := s.GetOwnedVersion(ctx, workspaceID, agentID, versionID)
	if err != nil {
		return engine.AgentSnapshot{}, err
	}
	var snap domain.AgentSnapshot
	if err := json.Unmarshal([]byte(version.SnapshotJSON), &snap); err != nil {
		return engine.AgentSnapshot{}, fmt.Errorf("decode agent snapshot: %w", err)
	}

	// 兼容旧版本快照，旧版本默认允许访问网络。
	if !snap.NetworkPolicySet {
		snap.AllowNetwork = true
	}

	//重新检查知识库是否属于当前空间
	snap.KBIDs, err = s.resolveSnapshotKBs(ctx, workspaceID, snap.KBIDs)
	if err != nil {
		return engine.AgentSnapshot{}, err
	}

	// 已绑定技能却没有配置解析器时，不能静默跳过。
	if len(snap.SkillVersionIDs) > 0 && s.skills == nil {
		return engine.AgentSnapshot{}, errors.New("skill resolver is not configured")
	}

	// 将数据库快照包装为运行时快照。
	result := engine.AgentSnapshot{
		AgentSnapshot: snap,
	}

	// 根据快照固定的技能版本 ID，逐个恢复技能内容。
	for _, vid := range snap.SkillVersionIDs {
		sp, err := s.skills.GetSpec(ctx, vid)
		if err != nil {
			return engine.AgentSnapshot{}, fmt.Errorf("resolve skill version %s: %w", vid, err)
		}

		// 复核技能归属和发布状态。
		if sp.WorkspaceID != workspaceID ||
			sp.Status != "published" {
			return engine.AgentSnapshot{}, fmt.Errorf("%w: skill version not available", ErrInvalidArgument)
		}

		// 将平台层的技能转换为运行时需要的结构。
		result.Skills = append(result.Skills, skillrunner.Spec{
			VersionID:              sp.VersionID,
			Name:                   sp.Name,
			Description:            sp.Description,
			Body:                   sp.Body,
			AllowedTools:           sp.AllowedTools,
			AllowedKBs:             sp.AllowedKBs,
			DisableModelInvocation: sp.DisableModelInvocation,
			RequiresNetwork:        sp.RequiresNetwork,
		})
	}

	return result, nil

}

func (s *Service) resolveSnapshotTools(
	ctx context.Context, workspaceID string, requested []string,
) ([]string, []string, error) {
	if len(requested) == 0 {
		return nil, nil, nil
	}
	if s.tools == nil {
		return nil, nil, errors.New("tool version resolver is not configured")
	}

	toolIDs := make([]string, 0, len(requested))
	versionIDs := make([]string, 0, len(requested))
	seen := make(map[string]struct{}, len(requested))
	for _, raw := range requested {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, nil, fmt.Errorf("%w: tool_ids must contain valid UUIDs", ErrInvalidArgument)
		}
		toolID := id.String()
		if _, exists := seen[toolID]; exists {
			continue
		}
		versionID, err := s.tools.ResolvePublishedToolVersionID(ctx, workspaceID, toolID)
		if err != nil {
			return nil, nil, fmt.Errorf("pin tool %s: %w", toolID, err)
		}

		// 两个切片同序保存。ToolID 用于编辑，VersionID 用于复现执行。
		seen[toolID] = struct{}{}
		toolIDs = append(toolIDs, toolID)
		versionIDs = append(versionIDs, versionID)
	}
	return toolIDs, versionIDs, nil
}

// resolveSnapshotKBs 返回本版本可绑定的知识库 ID，保留首次出现的顺序。
func (s *Service) resolveSnapshotKBs(ctx context.Context, workspaceID string, requested []string) ([]string, error) {
	var ids []string
	seen := make(map[string]bool, len(requested))

	for _, raw := range requested {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}

		id, err := uuid.Parse(value)
		if err != nil {
			return nil, fmt.Errorf("%w: kb_ids must contain valid UUIDs", ErrInvalidArgument)
		}

		// 用规范化后的 UUID 去重，同一个知识库只查一次。
		kbID := id.String()
		if seen[kbID] {
			continue
		}

		if s.kbs == nil {
			return nil, errors.New("knowledge base resolver is not configured")
		}
		ok, err := s.kbs.KBExists(ctx, workspaceID, kbID)
		if err != nil {
			return nil, fmt.Errorf("check knowledge base %s: %w", kbID, err)
		}
		if !ok {
			return nil, ErrKBNotVisible
		}

		seen[kbID] = true
		ids = append(ids, kbID)
	}
	return ids, nil
}

// 校验技能所需权限,并按首次出现的顺序固定版本
func (s *Service) resolveSnapshotSkills(ctx context.Context, workspaceID string,
	requestedSkill, toolIDs, kbIDs []string, AllowNetwork bool) ([]string, error) {
	if len(requestedSkill) == 0 {
		return nil, nil
	}
	if s.skills == nil {
		return nil, errors.New("skill resolver is not configured")
	}

	if len(toolIDs) > 0 && s.tools == nil {
		return nil, errors.New("tool version resolver is not configured")
	}

	//技能按名称声明工具,只收集当前agent,已绑定的工具名
	toolNames := make(map[string]bool, len(toolIDs))
	for _, id := range toolIDs {
		meta, err := s.tools.GetToolMeta(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get tool %s: %w", id, err)
		}
		if meta.WorkspaceID != workspaceID {
			return nil, fmt.Errorf("%w: tool outside workspace", ErrInvalidArgument)
		}
		toolNames[meta.Name] = true
	}

	//将已经绑定的知识库ID 转为集合, 方便后续检查
	boundKBs := make(map[string]bool, len(kbIDs))
	for _, id := range kbIDs {
		boundKBs[id] = true
	}

	var ids []string
	seen := make(map[string]bool, len(requestedSkill))
	names := make(map[string]bool, len(requestedSkill))

	for _, raw := range requestedSkill {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}

		//把UUID规范化,避免同一个版本被重复绑定
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid skill version ID", ErrInvalidArgument)
		}
		vid := id.String()
		if seen[vid] {
			continue
		}

		//读取技能配置,检查工作空间和发布状态
		sp, err := s.skills.GetSpec(ctx, vid)
		if errors.Is(err, skill.ErrSkillNotFound) {
			return nil, fmt.Errorf("%w: skill version not available", ErrInvalidArgument)
		}
		if err != nil {
			return nil, fmt.Errorf("resolve skill version %s: %w", vid, err)
		}

		if sp.WorkspaceID != workspaceID || sp.Status != "published" {
			return nil, fmt.Errorf("%w: skill version not available", ErrInvalidArgument)
		}

		//同一版本已在上面去重,Eino按名称加载,不能让两个版本共同一个名字
		if names[sp.Name] {
			return nil, fmt.Errorf("%w:duplicate skill name %q", ErrInvalidArgument, sp.Name)
		}
		names[sp.Name] = true

		//技能需要联网,但是agent禁止联网
		if sp.RequiresNetwork && !AllowNetwork {
			return nil, fmt.Errorf("%w: skill %s requires network", ErrInvalidArgument, sp.Name)
		}

		for _, name := range sp.AllowedTools {
			if !toolNames[name] {
				return nil, fmt.Errorf("%w: skill %s requires tool %s", ErrInvalidArgument, sp.Name, name)
			}
		}

		//技能要求的知识库也必须已经绑定给agent
		for _, kbID := range sp.AllowedKBs {
			if !boundKBs[kbID] {
				return nil, fmt.Errorf("%w: skill %s requires KB %s", ErrInvalidArgument, sp.Name, kbID)
			}
		}
		// 全部检查通过后才允许写入快照。
		seen[vid] = true
		ids = append(ids, vid)
	}
	return ids, nil
}
