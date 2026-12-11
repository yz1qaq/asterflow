# Go 索引事务

新建文件并依次写入结构体、向量文本编码和 Index 实现。 沿用 Final 的向量字面量与整篇替换。复用上一轮的行锁和 sqlc，并检查输入片段属于同一文档。 候选在独立 pgvector 验证 3→2 替换、第二段错维回滚、混合文档及不符知识库拒绝、空输入保持旧数据。待学员保存。

```go
package retriever

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

type PgvectorRetriever struct {
	db       *pgxpool.Pool
	embedder Embedder
}

func NewPgvectorRetriever(db *pgxpool.Pool, embedder Embedder) *PgvectorRetriever {
	return &PgvectorRetriever{db: db, embedder: embedder}
}

func (r *PgvectorRetriever) Embedder() Embedder {
	return r.embedder
}

// vectorLiteral 把向量编码为 pgvector 接受的文本，例如 "[0.25,0.75]"。
func vectorLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, value := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(value), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func (r *PgvectorRetriever) Index(ctx context.Context, kbID string, chunks []Chunk) error {
	if len(chunks) == 0 {
		return nil
	}
	kbUUID, err := uuid.Parse(kbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}
	docUUID, err := uuid.Parse(chunks[0].DocID)
	if err != nil {
		return fmt.Errorf("parse doc id: %w", err)
	}

	// 整批将替换一篇文档的索引，写入前检查每个片段的归属和序号。
	for _, c := range chunks {
		id, err := uuid.Parse(c.DocID)
		if err != nil || id != docUUID {
			return fmt.Errorf("chunk %d has unexpected doc id %q", c.Ordinal, c.DocID)
		}
		if c.Ordinal < 0 || c.Ordinal > math.MaxInt32 {
			return fmt.Errorf("chunk ordinal out of range: %d", c.Ordinal)
		}
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin index: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 三条 SQL 都通过 q 执行，共用 tx 持有的连接和文档行锁。
	q := pgstore.New(tx)
	if _, err := q.LockDocumentForIndex(ctx, pgstore.LockDocumentForIndexParams{
		KbID: kbUUID, ID: docUUID,
	}); err != nil {
		return fmt.Errorf("lock document for index: %w", err)
	}
	if err := q.DeleteDocumentChunks(ctx, pgstore.DeleteDocumentChunksParams{
		KbID: kbUUID, DocID: docUUID,
	}); err != nil {
		return fmt.Errorf("delete old chunks: %w", err)
	}

	for _, c := range chunks {
		if err := q.InsertDocumentChunk(ctx, pgstore.InsertDocumentChunkParams{
			KbID:          kbUUID,
			DocID:         docUUID,
			Ordinal:       int32(c.Ordinal),
			Content:       c.Content,
			EmbeddingText: vectorLiteral(c.Embedding),
		}); err != nil {
			return fmt.Errorf("insert chunk %d: %w", c.Ordinal, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit index: %w", err)
	}
	return nil
}
```
