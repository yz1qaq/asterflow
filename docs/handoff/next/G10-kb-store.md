# G10 知识库存储层

正式仓库的 kb.sql、生成代码和 pgvector-go v0.2.2 已保存，sqlc 包编译通过。以下是学员手写候选，已用实际 sqlc 和领域代码在临时副本中编译通过，尚待正式入库联调。创建只返回 error，读路径统一映射业务对象；缺失行提供可识别的错误。

## internal/domain/kb.go

```go
package domain

import "time"

type KnowledgeBase struct {
	ID             string    `json:"id"`
	WorkspaceID    string    `json:"workspace_id"`
	Name           string    `json:"name"`
	ChunkingConfig string    `json:"chunking_config"`
	EmbeddingModel string    `json:"embedding_model"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
```

## internal/platform/kb/postgres_store.go

```go
package kb

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

var ErrKBNotFound = errors.New("kb not found")

type PostgresStore struct {
	q *pgstore.Queries
}

func NewPostgresStore(q *pgstore.Queries) *PostgresStore {
	return &PostgresStore{q: q}
}

func (s *PostgresStore) CreateKB(ctx context.Context, kb *domain.KnowledgeBase) error {
	// 业务层传字符串 ID，sqlc 的插入参数要求 UUID。
	id, err := uuid.Parse(kb.ID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}

	// SQL 显式传入这些列，空字符串需要在这里填上默认值。
	_, err = s.q.CreateKB(ctx, pgstore.CreateKBParams{
		ID:             id,
		WorkspaceID:    kb.WorkspaceID,
		Name:           kb.Name,
		ChunkingConfig: cmp.Or(kb.ChunkingConfig, "{}"),
		EmbeddingModel: kb.EmbeddingModel,
		Status:         cmp.Or(kb.Status, "active"),
		CreatedBy:      kb.CreatedBy,
	})
	if err != nil {
		return fmt.Errorf("create kb: %w", err)
	}
	return nil
}

func kbFromRow(row pgstore.Kb) *domain.KnowledgeBase {
	return &domain.KnowledgeBase{
		ID:             row.ID.String(),
		WorkspaceID:    row.WorkspaceID,
		Name:           row.Name,
		ChunkingConfig: row.ChunkingConfig,
		EmbeddingModel: row.EmbeddingModel,
		Status:         row.Status,
		CreatedBy:      row.CreatedBy,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func (s *PostgresStore) GetKB(ctx context.Context, kbID string) (*domain.KnowledgeBase, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	row, err := s.q.GetKB(ctx, id)
	// 查询成功但没有匹配记录，调用方可以单独处理。
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrKBNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get kb: %w", err)
	}
	return kbFromRow(row), nil
}

func (s *PostgresStore) ListKBs(ctx context.Context, workspaceID string) ([]*domain.KnowledgeBase, error) {
	rows, err := s.q.ListKBs(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list kbs: %w", err)
	}

	// 预留容量，空空间得到长度为 0 的切片。
	bases := make([]*domain.KnowledgeBase, 0, len(rows))
	for _, row := range rows {
		bases = append(bases, kbFromRow(row))
	}
	return bases, nil
}
```
