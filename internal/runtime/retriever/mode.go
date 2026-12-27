package retriever

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

const (
	ModeBM25   = "bm25"
	ModeVector = "vector"
	ModeHybrid = "hybrid"
)

type ModeSearcher interface {
	SearchMode(ctx context.Context, kbID, query string, k int, mode string) ([]Passage, error)
}

var _ ModeSearcher = (*PgvectorRetriever)(nil)

func (r *PgvectorRetriever) SearchMode(
	ctx context.Context, kbID, query string, k int, mode string,
) ([]Passage, error) {
	if k <= 0 {
		k = 5
	}

	switch mode {
	case ModeBM25:
		return r.bm25Only(ctx, kbID, query, k)
	case ModeVector:
		return r.vectorOnly(ctx, kbID, query, k)
	default:
		// 沿用 Final：hybrid、空值和未知值都交给已有的混合检索。
		return r.Search(ctx, kbID, query, k)
	}
}

func (r *PgvectorRetriever) bm25Only(
	ctx context.Context, kbID, query string, k int,
) ([]Passage, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	// 全文检索直接使用问题原文。
	rows, err := pgstore.New(r.db).SearchKeywordChunks(ctx, pgstore.SearchKeywordChunksParams{
		KbID:      id,
		QueryText: query,
		TopK:      int64(k),
	})
	if err != nil {
		return nil, fmt.Errorf("keyword search: %w", err)
	}

	passages := make([]Passage, 0, len(rows))
	for _, row := range rows {
		passages = append(passages, Passage{
			ChunkID: row.ChunkID.String(),
			DocID:   row.DocID.String(),
			Text:    row.Content,
			Score:   row.Score,
		})
	}
	return passages, nil
}

func (r *PgvectorRetriever) vectorOnly(
	ctx context.Context, kbID, query string, k int,
) ([]Passage, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	// 问题和已入库的片段使用同一个嵌入器。
	vector, err := r.queryVector(ctx, query)
	if err != nil {
		return nil, err
	}
	rows, err := pgstore.New(r.db).SearchVectorChunks(ctx, pgstore.SearchVectorChunksParams{
		KbID:        id,
		QueryVector: vector,
		TopK:        int64(k),
	})
	if err != nil {
		return nil, fmt.Errorf("vector search: %w", err)
	}

	passages := make([]Passage, 0, len(rows))
	for _, row := range rows {
		passages = append(passages, Passage{
			ChunkID: row.ChunkID.String(),
			DocID:   row.DocID.String(),
			Text:    row.Content,
			Score:   row.Score,
		})
	}
	return passages, nil
}
