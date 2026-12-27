package audit

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

type PostgresStore struct {
	q *pgstore.Queries
}

func NewPostgresStore(q *pgstore.Queries) *PostgresStore {
	return &PostgresStore{q: q}
}

// InsertSkillTrigger 记录本次会话实际加载的技能版本。
func (s *PostgresStore) InsertSkillTrigger(ctx context.Context, in domain.SkillTriggerInput) error {
	cid, err := uuid.Parse(in.ConversationID)
	if err != nil {
		return fmt.Errorf("parse conversation id: %w", err)
	}
	// 技能版本来自 Agent 快照，缺失或格式错误时不能写入审计记录。
	vid, err := uuid.Parse(in.SkillVersionID)
	if err != nil {
		return fmt.Errorf("parse skill version id: %w", err)
	}

	// 同一版本可以触发多次，每次都分配独立的记录 ID。
	err = s.q.InsertSkillTrigger(ctx, pgstore.InsertSkillTriggerParams{
		ID:             uuid.New(),
		WorkspaceID:    in.WorkspaceID,
		ConversationID: cid,
		SkillVersionID: vid,
		SkillName:      in.SkillName,
		Source:         in.Source,
	})
	if err != nil {
		return fmt.Errorf("insert skill trigger: %w", err)
	}

	return nil
}
