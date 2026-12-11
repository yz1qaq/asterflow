package retriever

import (
	"context"
	"errors"
)

var ErrDocumentSuperseded = errors.New("document content has changed")

// Chunk 是写入索引的一个片段。Ordinal 从 0 开始，表示它在文档中的顺序。
type Chunk struct {
	ID        string
	DocID     string
	Ordinal   int
	Content   string
	Embedding []float32
}

// Passage 是一次检索命中的片段，保留来源以便回答时引用。
type Passage struct {
	DocID   string  `json:"doc_id"`
	ChunkID string  `json:"chunk_id"`
	Text    string  `json:"text"`
	Score   float64 `json:"score"`
}

// Searcher 描述摄取服务和查询服务需要的索引能力。
type Searcher interface {
	Index(ctx context.Context, kbID, contentHash string, chunks []Chunk) error
	Search(ctx context.Context, kbID, query string, k int) ([]Passage, error)
	Embedder() Embedder
}
