package skill

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

type PostgresStore struct {
	q *pgstore.Queries
}

func NewPostgresStore(q *pgstore.Queries) *PostgresStore {
	return &PostgresStore{q: q}
}

func (s *PostgresStore) CreateSkillWithVersion(
	ctx context.Context, sk *domain.Skill, v *domain.SkillVersion,
) error {
	// 首版必须属于本次创建的技能，并且版本号必须为 1。
	if v.SkillID != sk.ID {
		return fmt.Errorf("skill version does not belong to the skill being created")
	}
	if v.Version != 1 {
		return fmt.Errorf("initial skill version must be 1, got %d", v.Version)
	}
	// 业务对象使用字符串 ID，sqlc 根据数据库列类型生成了 uuid.UUID。
	skillID, err := uuid.Parse(sk.ID)
	if err != nil {
		return fmt.Errorf("parse skill id: %w", err)
	}
	versionID, err := uuid.Parse(v.ID)
	if err != nil {
		return fmt.Errorf("parse skill version id: %w", err)
	}

	// 主记录和首版共用一条 SQL；版本的归属和序号由该语句确定。
	err = s.q.CreateSkillWithVersion(ctx, pgstore.CreateSkillWithVersionParams{
		SkillID:          skillID,
		WorkspaceID:      sk.WorkspaceID,
		Name:             sk.Name,
		Category:         sk.Category,
		SkillCreatedBy:   sk.CreatedBy,
		VersionID:        versionID,
		FrontmatterJson:  v.FrontmatterJSON,
		BodyMd:           v.BodyMD,
		VersionStatus:    v.Status,
		VersionCreatedBy: v.CreatedBy,
	})
	if err != nil {
		return fmt.Errorf("create skill with version: %w", err)
	}
	return nil
}

func notFound(what string, err error) error {
	// 查询成功执行但没有匹配行时，告诉调用方缺的是哪种记录。
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s not found", what)
	}
	return fmt.Errorf("get %s: %w", what, err)
}

func (s *PostgresStore) GetSkill(ctx context.Context, skillID string) (*domain.Skill, error) {
	id, err := uuid.Parse(skillID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid skill id", ErrInvalidSkill)
	}

	// 主记录按技能 ID 查询，包含空间和名称。
	row, err := s.q.GetSkill(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSkillNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get skill: %w", err)
	}
	return skillFromRow(row), nil
}

func skillFromRow(r pgstore.Skill) *domain.Skill {
	return &domain.Skill{
		ID:          r.ID.String(),
		WorkspaceID: r.WorkspaceID,
		Name:        r.Name,
		Category:    r.Category,
		CreatedBy:   r.CreatedBy,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

func (s *PostgresStore) GetSkillVersion(ctx context.Context, versionID string) (*domain.SkillVersion, error) {
	id, err := uuid.Parse(versionID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid skill version id", ErrInvalidSkill)
	}

	// 按版本自身的 ID 读取固定的正文和声明。
	row, err := s.q.GetSkillVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSkillNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get skill version: %w", err)
	}
	return skillVersionFromRow(row), nil
}

func skillVersionFromRow(r pgstore.SkillVersion) *domain.SkillVersion {
	return &domain.SkillVersion{
		ID:              r.ID.String(),
		SkillID:         r.SkillID.String(),
		Version:         int(r.Version),
		FrontmatterJSON: r.FrontmatterJson,
		BodyMD:          r.BodyMd,
		Status:          r.Status,
		CreatedBy:       r.CreatedBy,
		CreatedAt:       r.CreatedAt,
	}
}

func (s *PostgresStore) ListSkills(ctx context.Context, workspaceID string) ([]*domain.Skill, error) {
	rows, err := s.q.ListSkills(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}

	// 即使库中没有匹配记录，也返回空切片，让前端收到 []。
	items := make([]*domain.Skill, 0, len(rows))
	for _, row := range rows {
		items = append(items, skillFromRow(row))
	}
	return items, nil
}

func (s *PostgresStore) ListSkillVersions(ctx context.Context, skillID string) ([]*domain.SkillVersion, error) {
	id, err := uuid.Parse(skillID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid skill id", ErrInvalidSkill)
	}
	rows, err := s.q.ListSkillVersions(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list skill versions: %w", err)
	}

	// 使用已有的行转换，保留每一版各自的正文和状态。
	items := make([]*domain.SkillVersion, 0, len(rows))
	for _, row := range rows {
		items = append(items, skillVersionFromRow(row))
	}
	return items, nil
}

func (s *PostgresStore) CreateSkillVersion(ctx context.Context, v *domain.SkillVersion) error {
	// ID 标识这次新增的版本；SkillID 指向已经存在的技能。
	id, err := uuid.Parse(v.ID)
	if err != nil {
		return fmt.Errorf("parse version id: %w", err)
	}
	skillID, err := uuid.Parse(v.SkillID)
	if err != nil {
		return fmt.Errorf("parse skill id: %w", err)
	}

	// 版本号与草稿内容由 Service 准备，Store 负责把它们写入同一行。
	_, err = s.q.CreateSkillVersion(ctx, pgstore.CreateSkillVersionParams{
		ID:              id,
		SkillID:         skillID,
		Version:         int32(v.Version),
		FrontmatterJson: v.FrontmatterJSON,
		BodyMd:          v.BodyMD,
		Status:          v.Status,
		CreatedBy:       v.CreatedBy,
	})
	if err != nil {
		return fmt.Errorf("create skill version: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpdateSkillVersionStatus(ctx context.Context, versionID, status string) error {
	id, err := uuid.Parse(versionID)
	if err != nil {
		return fmt.Errorf("%w: invalid skill version id", ErrInvalidSkill)
	}

	// 用版本自身的 ID 定位，其他版本保留原状态。
	affected, err := s.q.UpdateSkillVersionStatus(ctx, pgstore.UpdateSkillVersionStatusParams{
		ID:     id,
		Status: status,
	})
	if err != nil {
		return fmt.Errorf("update skill version status: %w", err)
	}

	// UPDATE 找不到记录时也能成功执行，用行数区分版本不存在。
	if affected == 0 {
		return ErrSkillNotFound
	}
	return nil
}

func (s *PostgresStore) CreateSubscription(
	ctx context.Context,
	sub *domain.SkillSubscription,
) error {
	sid, err := uuid.Parse(sub.SkillID)
	if err != nil {
		return fmt.Errorf("parse skill id: %w", err)
	}
	vid, err := uuid.Parse(sub.VersionID)
	if err != nil {
		return fmt.Errorf("parse skill version ID: %w", err)
	}
	err = s.q.CreateSkillSubscription(ctx, pgstore.CreateSkillSubscriptionParams{
		SkillID: sid, VersionID: vid, AgentID: sub.AgentID, WorkspaceID: sub.WorkspaceID,
	})
	if err != nil {
		return fmt.Errorf("create subscription: %w", err)
	}
	return nil
}

func (s *PostgresStore) ListSubscriptionsForAgent(
	ctx context.Context,
	agentID string,
) ([]*domain.SkillSubscription, error) {
	rows, err := s.q.ListSubscriptionsForAgent(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}

	// 按查询顺序还原订阅关系，
	// 保留每条记录指定的版本。
	items := make([]*domain.SkillSubscription, 0, len(rows))

	for _, row := range rows {
		items = append(items, &domain.SkillSubscription{
			SkillID:     row.SkillID.String(),
			VersionID:   row.VersionID.String(),
			AgentID:     row.AgentID,
			WorkspaceID: row.WorkspaceID,
			CreatedAt:   row.CreatedAt,
		})
	}

	return items, nil
}
