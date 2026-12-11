# G10 知识库创建与列表 Service

新增 internal/platform/kb/service.go。本轮仅组装创建和列表的存储依赖，检索器和异步队列随摄取实现接入。请求的空间和创建人由后续 Gin Handler 从鉴权上下文补入。正式 Store 已保存并编译；以下候选在临时副本用测试替身验证了创建、列表委托与写入失败，尚待学员保存。

```go
package kb

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
)

type Store interface {
	CreateKB(ctx context.Context, kb *domain.KnowledgeBase) error
	GetKB(ctx context.Context, kbID string) (*domain.KnowledgeBase, error)
	ListKBs(ctx context.Context, workspaceID string) ([]*domain.KnowledgeBase, error)
}

var _ Store = (*PostgresStore)(nil)

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

type CreateKBRequest struct {
	WorkspaceID    string `json:"-"`
	CreatedBy      string `json:"-"`
	Name           string `json:"name"`
	EmbeddingModel string `json:"embedding_model"`
}

func (s *Service) CreateKB(ctx context.Context, req CreateKBRequest) (*domain.KnowledgeBase, error) {
	// 创建时统一生成 ID 和初始状态，调用者只提供业务输入。
	now := time.Now()
	base := &domain.KnowledgeBase{
		ID:             uuid.NewString(),
		WorkspaceID:    req.WorkspaceID,
		Name:           req.Name,
		ChunkingConfig: `{"size":500,"overlap":100}`,
		EmbeddingModel: req.EmbeddingModel,
		Status:         "active",
		CreatedBy:      req.CreatedBy,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	// 只有持久化成功，才把这个新知识库交给调用方。
	if err := s.store.CreateKB(ctx, base); err != nil {
		return nil, fmt.Errorf("persist knowledge base: %w", err)
	}
	return base, nil
}

func (s *Service) ListKBs(ctx context.Context, workspaceID string) ([]*domain.KnowledgeBase, error) {
	return s.store.ListKBs(ctx, workspaceID)
}
```
