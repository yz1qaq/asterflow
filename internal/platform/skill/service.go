package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
)

// Spec 汇总某个技能版本的内容、权限声明和所属空间，供 Agent 读取。
type Spec struct {
	VersionID              string   //version-002
	WorkspaceID            string   // ws-001
	Name                   string   // order_triage
	Description            string   // 处理订单异常问题
	Body                   string   // 订单处理步骤
	AllowedTools           []string // get_order
	AllowedKBs             []string // kb-001
	DisableModelInvocation bool
	RequiresNetwork        bool
	Status                 string
}

type Store interface {
	CreateSkillWithVersion(ctx context.Context, sk *domain.Skill, v *domain.SkillVersion) error
	ListSkills(ctx context.Context, workspaceID string) ([]*domain.Skill, error)
	GetSkill(ctx context.Context, skillID string) (*domain.Skill, error)
	ListSkillVersions(ctx context.Context, skillID string) ([]*domain.SkillVersion, error)
	CreateSkillVersion(ctx context.Context, v *domain.SkillVersion) error
	GetSkillVersion(ctx context.Context, versionID string) (*domain.SkillVersion, error)
	UpdateSkillVersionStatus(ctx context.Context, versionID, status string) error

	CreateSubscription(ctx context.Context, sub *domain.SkillSubscription) error
	ListSubscriptionsForAgent(ctx context.Context, agentID string) ([]*domain.SkillSubscription, error)
}

const maxBodyLen = 8000

var _ Store = (*PostgresStore)(nil)

type ToolChecker interface {
	ToolExistsByName(ctx context.Context, workspaceID, name string) (bool, error)
}
type KBChecker interface {
	KBExists(ctx context.Context, workspaceID, kbID string) (bool, error)
}

type Service struct {
	store       Store
	toolChecker ToolChecker
	kbChecker   KBChecker
}

func NewService(store Store, toolChecker ToolChecker) *Service {
	return &Service{store: store, toolChecker: toolChecker}
}

func (s *Service) WithKBChecker(checker KBChecker) *Service {
	// 启动时为当前技能服务配置知识库检查器。
	s.kbChecker = checker
	return s
}

type CreateSkillRequest struct {
	WorkspaceID string `json:"-"`
	CreatedBy   string `json:"-"`
	Category    string `json:"category"`
	SkillMD     string `json:"skill_md"`
}

var ErrInvalidSkill = errors.New("invalid skill")
var ErrSkillNotFound = errors.New("skill not found")

// 根据skillID获得skill,并且保证属于某个workspace
func (s *Service) getSkillInWorkspace(ctx context.Context, skillID, workspaceID string) (*domain.Skill, error) {
	if workspaceID == "" {
		return nil, ErrSkillNotFound
	}
	sk, err := s.store.GetSkill(ctx, skillID)
	if err != nil {
		return nil, err
	}
	if sk.WorkspaceID != workspaceID {
		return nil, ErrSkillNotFound
	}
	return sk, nil
}

func (s *Service) CreateSkill(ctx context.Context, req CreateSkillRequest) (*domain.Skill, *domain.SkillVersion, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" || strings.TrimSpace(req.CreatedBy) == "" {
		return nil, nil, fmt.Errorf("%w: workspace id and creator are required", ErrInvalidSkill)
	}

	// 从同一份 SKILL.md 取出技能名称、版本声明和正文。
	fm, body, err := ParseSkill(req.SkillMD)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalidSkill, err)
	}
	if strings.TrimSpace(fm.Name) == "" {
		return nil, nil, fmt.Errorf("%w: skill name is required", ErrInvalidSkill)
	}
	fmJSON, err := json.Marshal(fm)
	if err != nil {
		return nil, nil, fmt.Errorf("encode skill frontmatter: %w", err)
	}

	now := time.Now()
	sk := &domain.Skill{
		ID:          uuid.NewString(),
		WorkspaceID: req.WorkspaceID,
		Name:        fm.Name,
		Category:    req.Category,
		CreatedBy:   req.CreatedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	// 首版使用自己的 ID，通过 SkillID 指回刚创建的主记录。
	v := &domain.SkillVersion{
		ID:              uuid.NewString(),
		SkillID:         sk.ID,
		Version:         1,
		FrontmatterJSON: string(fmJSON),
		BodyMD:          body,
		Status:          "draft",
		CreatedBy:       req.CreatedBy,
		CreatedAt:       now,
	}

	if err := s.store.CreateSkillWithVersion(ctx, sk, v); err != nil {
		return nil, nil, fmt.Errorf("create skill with version: %w", err)
	}
	return sk, v, nil
}

func (s *Service) ListSkills(ctx context.Context, workspaceID string) ([]*domain.Skill, error) {
	return s.store.ListSkills(ctx, workspaceID)
}

func (s *Service) ListVersions(ctx context.Context, skillID, workspaceID string) ([]*domain.SkillVersion, error) {

	sk, err := s.getSkillInWorkspace(ctx, skillID, workspaceID)
	if err != nil {
		return nil, err
	}
	return s.store.ListSkillVersions(ctx, sk.ID)
}

func (s *Service) ValidateVersion(ctx context.Context, skillID, versionID, workspaceID string, requirePublished bool) error {
	sk, err := s.getSkillInWorkspace(ctx, skillID, workspaceID)
	if err != nil {
		return err
	}
	v, err := s.store.GetSkillVersion(ctx, versionID)
	if err != nil {
		return err
	}
	if v.SkillID != sk.ID {
		return ErrSkillNotFound
	}
	if requirePublished && v.Status != "published" {
		return fmt.Errorf("%w: skill version must be published", ErrInvalidSkill)
	}
	return nil

}

func (s *Service) CreateVersion(
	ctx context.Context, skillID, workspaceID, skillMD, createdBy string,
) (*domain.SkillVersion, error) {
	if strings.TrimSpace(createdBy) == "" {
		return nil, fmt.Errorf("%w: creator is required", ErrInvalidSkill)
	}

	// 复用版本列表：先确认技能属于当前空间，再取得已有版本。
	existing, err := s.ListVersions(ctx, skillID, workspaceID)
	if err != nil {
		return nil, err
	}

	// 同一份 SKILL.md 分开保存：声明转成 JSON，正文保留 Markdown。
	fm, body, err := ParseSkill(skillMD)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSkill, err)
	}
	fmJSON, err := json.Marshal(fm)
	if err != nil {
		return nil, fmt.Errorf("encode skill frontmatter: %w", err)
	}

	// 每次追加都创建独立草稿；旧版继续通过同一个 SkillID 查询。
	v := &domain.SkillVersion{
		ID:              uuid.NewString(),
		SkillID:         skillID,
		Version:         len(existing) + 1,
		FrontmatterJSON: string(fmJSON),
		BodyMD:          body,
		Status:          "draft",
		CreatedBy:       createdBy,
		CreatedAt:       time.Now(),
	}
	if err := s.store.CreateSkillVersion(ctx, v); err != nil {
		return nil, fmt.Errorf("create skill version: %w", err)
	}
	return v, nil
}

func frontmatterOf(v *domain.SkillVersion) (Frontmatter, error) {
	// 保存草稿时声明已经转成 JSON，这里恢复成 Go 结构体。
	var fm Frontmatter
	if err := json.Unmarshal([]byte(v.FrontmatterJSON), &fm); err != nil {
		return Frontmatter{}, fmt.Errorf("unmarshal frontmatter: %w", err)
	}
	return fm, nil
}

func (s *Service) Publish(ctx context.Context, versionID string) error {
	// 读取用户选中的那一版，校验它实际保存的声明和正文。
	v, err := s.store.GetSkillVersion(ctx, versionID)
	if err != nil {
		return fmt.Errorf("get skill version: %w", err)
	}

	fm, err := frontmatterOf(v)
	if err != nil {
		return err
	}

	// 发布时必须具备技能名称和描述。
	if fm.Name == "" || fm.Description == "" {
		return fmt.Errorf(
			"%w: 发布要求 name 与 description 非空",
			ErrInvalidSkill,
		)
	}

	// 按 Unicode 字符数量检查正文长度。
	if utf8.RuneCountInString(v.BodyMD) > maxBodyLen {
		return fmt.Errorf(
			"%w: 正文超过 %d 字符上限",
			ErrInvalidSkill,
			maxBodyLen,
		)
	}

	// 版本通过 SkillID 关联主记录，获取技能所属的工作空间。
	sk, err := s.store.GetSkill(ctx, v.SkillID)
	if err != nil {
		return err
	}

	// 检查声明中允许使用的所有工具。
	if s.toolChecker != nil {
		for _, name := range fm.AllowedTools {
			ok, err := s.toolChecker.ToolExistsByName(
				ctx, sk.WorkspaceID, name,
			)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf(
					"%w: allowed-tools 引用了不存在的工具 %s",
					ErrInvalidSkill, name,
				)
			}
		}
	}

	// 检查声明中允许访问的所有知识库。
	if s.kbChecker != nil {
		for _, kbID := range fm.AllowedKBs {
			ok, err := s.kbChecker.KBExists(
				ctx, sk.WorkspaceID, kbID,
			)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf(
					"%w: allowed-kbs 引用了不可用的知识库 %s",
					ErrInvalidSkill, kbID,
				)
			}
		}
	}

	// 全部检查通过后，才写入这一个版本的发布状态。
	return s.store.UpdateSkillVersionStatus(
		ctx, versionID, "published",
	)
}

func (s *Service) Subscribe(ctx context.Context, skillID, versionID, agentID string) error {
	// 从主记录取得技能所属的工作空间。
	sk, err := s.store.GetSkill(ctx, skillID)
	if err != nil {
		return fmt.Errorf("get skill: %w", err)
	}
	// 版本必须属于这个技能，并且已经发布。
	v, err := s.store.GetSkillVersion(ctx, versionID)
	if err != nil {
		return fmt.Errorf("get skill version: %w", err)
	}

	if v.SkillID != sk.ID {
		return ErrSkillNotFound
	}
	if v.Status != "published" {
		return fmt.Errorf(
			"%w: skill version must be published",
			ErrInvalidSkill,
		)
	}
	// 已按 Agent 过滤，只需比较技能和具体版本。
	existing, err := s.store.ListSubscriptionsForAgent(
		ctx, agentID,
	)
	if err != nil {
		return fmt.Errorf("list subscriptions: %w", err)
	}
	for _, sub := range existing {
		if sub.SkillID == sk.ID && sub.VersionID == v.ID {
			// 已经订阅过这一版，重试时直接返回成功。
			return nil
		}
	}
	// 新增一条关联，保留该 Agent 对其他版本的订阅。
	sub := &domain.SkillSubscription{
		SkillID:     sk.ID,
		VersionID:   v.ID,
		AgentID:     agentID,
		WorkspaceID: sk.WorkspaceID,
		CreatedAt:   time.Now(),
	}

	return s.store.CreateSubscription(ctx, sub)
}

// GetSpec 按指定的版本 ID 组装技能信息。
func (s *Service) GetSpec(ctx context.Context, versionID string) (*Spec, error) {
	// 读取指定版本，避免新版本改变旧 Agent 的技能内容。
	v, err := s.store.GetSkillVersion(ctx, versionID)
	if err != nil {
		return nil, fmt.Errorf("get skill version: %w", err)
	}

	// 声明在保存时已转成 JSON，复用发布时的解析方法。
	fm, err := frontmatterOf(v)
	if err != nil {
		return nil, err
	}

	// 版本表没有工作空间字段，需要从技能主记录读取。
	sk, err := s.store.GetSkill(ctx, v.SkillID)
	if err != nil {
		return nil, fmt.Errorf("get skill: %w", err)
	}

	return &Spec{
		VersionID:              v.ID,
		WorkspaceID:            sk.WorkspaceID,
		Name:                   fm.Name,
		Description:            fm.Description,
		Body:                   v.BodyMD,
		AllowedTools:           fm.AllowedTools,
		AllowedKBs:             fm.AllowedKBs,
		DisableModelInvocation: fm.DisableModelInvocation,
		RequiresNetwork:        fm.RequiresNetwork,
		Status:                 v.Status,
	}, nil
}

// SpecsForAgent 按订阅表的顺序读取一个 Agent 订阅的所有技能版本。
func (s *Service) SpecsForAgent(ctx context.Context, agentID string) ([]*Spec, error) {
	subs, err := s.store.ListSubscriptionsForAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}

	// 用每条订阅的 VersionID 读取精确版本，
	// 任何一条失败都返回错误。
	var specs []*Spec

	for _, sub := range subs {
		spec, err := s.GetSpec(ctx, sub.VersionID)
		if err != nil {
			return nil, fmt.Errorf(
				"get subscribed skill version %s: %w",
				sub.VersionID, err,
			)
		}

		specs = append(specs, spec)
	}
	return specs, nil
}
