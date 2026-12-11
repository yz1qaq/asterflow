package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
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
}

type KBResolver interface {
	KBExists(ctx context.Context, workspaceID, kbID string) (bool, error)
}

type Store interface {
	CreateAgentWithInitialVersion(context.Context, *domain.Agent, *domain.AgentVersion) error
	AppendAgentVersion(context.Context, string, *domain.AgentVersion) error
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
}

type CreateAgentRequest struct {
	WorkspaceID string `json:"-"`
	CreatedBy   string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Template    string `json:"template"`
	VersionInput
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

// GetRuntimeSnapshot 加载会话指定的 Agent 版本，在使用前复核知识库归属。
func (s *Service) GetRuntimeSnapshot(ctx context.Context, workspaceID, agentID, versionID string) (domain.AgentSnapshot, error) {
	var snapshot domain.AgentSnapshot
	version, err := s.GetOwnedVersion(ctx, workspaceID, agentID, versionID)
	if err != nil {
		return domain.AgentSnapshot{}, err
	}
	if err := json.Unmarshal([]byte(version.SnapshotJSON), &snapshot); err != nil {
		return domain.AgentSnapshot{}, fmt.Errorf("decode agent snapshot: %w", err)
	}

	// 复用创建版本时的检查，只向引擎传递当前仍可访问的完整范围。
	ids, err := s.resolveSnapshotKBs(ctx, workspaceID, snapshot.KBIDs)
	if err != nil {
		return domain.AgentSnapshot{}, err
	}
	snapshot.KBIDs = ids
	return snapshot, nil
}

func (s *Service) ConfigureToolResolver(tools ToolVersionResolver) {
	s.tools = tools
}

func (s *Service) ConfigureKBResolver(kbs KBResolver) {
	s.kbs = kbs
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
