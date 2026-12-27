package audit

import (
	"context"
	"log"

	"github.com/yz1qaq/asterflow/internal/domain"
)

// SkillTriggerStore 只声明记录技能触发所需的写入能力。
type SkillTriggerStore interface {
	InsertSkillTrigger(ctx context.Context, in domain.SkillTriggerInput) error
}

// 编译时检查 PostgresStore 是否满足接口。
var _ SkillTriggerStore = (*PostgresStore)(nil)

type Service struct {
	store SkillTriggerStore
}

func NewService(store SkillTriggerStore) *Service {
	return &Service{store: store}
}

// RecordSkillTrigger 记录本轮实际加载的技能版本和触发来源。
func (s *Service) RecordSkillTrigger(ctx context.Context, in domain.SkillTriggerInput) {
	// 直接写入技能触发表，版本 ID 取自本轮快照。
	err := s.store.InsertSkillTrigger(ctx, in)
	if err != nil {
		// 审计失败只记日志，让调用方继续处理已经加载的技能。
		log.Printf(
			"insert skill trigger failed: conversation_id=%q skill=%q version_id=%q error=%v",
			in.ConversationID, in.SkillName, in.SkillVersionID, err,
		)
	}
}
