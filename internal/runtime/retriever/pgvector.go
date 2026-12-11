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

// 在同一个事务里替换整片文档
func (r *PgvectorRetriever) Index(ctx context.Context, kbID, contentHash string, chunks []Chunk) error {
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

	// 所有索引写操作共用同一事务和文档行锁。
	q := pgstore.New(tx)
	currentHash, err := q.LockDocumentForIndex(ctx, pgstore.LockDocumentForIndexParams{
		KbID: kbUUID, ID: docUUID,
	})
	if err != nil {
		return fmt.Errorf("lock document for index: %w", err)
	}
	// 同步写入的新哈希与这里的行锁互斥；旧任务不能覆盖新版索引。
	if currentHash != contentHash {
		return ErrDocumentSuperseded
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

	// 分块和处理状态在同一事务提交，避免在释放锁后误标新版。
	if err := q.MarkDocumentIndexed(ctx, docUUID); err != nil {
		return fmt.Errorf("mark document indexed: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit index: %w", err)
	}
	return nil
}

var _ Searcher = (*PgvectorRetriever)(nil)

// 混合检索
func (r *PgvectorRetriever) Search(ctx context.Context, kbID, query string, topK int) ([]Passage, error) {
	if topK <= 0 {
		topK = 5
	}
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	queryVector, err := r.queryVector(ctx, query)
	if err != nil {
		return nil, err
	}

	rows, err := pgstore.New(r.db).SearchHybridChunks(ctx, pgstore.SearchHybridChunksParams{
		KbID:        id,
		QueryText:   query,
		QueryVector: queryVector,
		TopK:        int64(topK),
	})
	if err != nil {
		return nil, fmt.Errorf("search chunks: %w", err)
	}

	// 保留 SQL 的融合排序，让上层可以使用片段正文、出处和分数。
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

// queryVector 把一个问题转成 pgvector 查询参数。
func (r *PgvectorRetriever) queryVector(ctx context.Context, query string) (string, error) {
	vectors, err := r.embedder.Embed(ctx, []string{query})
	if err != nil {
		return "", fmt.Errorf("embed query: %w", err)
	}

	// 本次只提交一个问题，返回的唯一向量应与嵌入器维数一致。
	if len(vectors) != 1 || len(vectors[0]) != r.embedder.Dim() {
		return "", fmt.Errorf("unexpected query embedding shape")
	}
	return vectorLiteral(vectors[0]), nil
}
