# 检索器公共契约

新建 retriever.go 并写入下方完整代码。将 go.mod 中已有 ACL v0.1.17 移至直接依赖区，删除旧的 indirect 行。 沿用 Final 的 Chunk、Passage 与 Searcher，把公共契约放到同一文件，后续 pgvector 实现 Index 和 Search。 候选在临时覆盖层通过编译和片段配对示例，尚未写索引。

```go
package retriever

import "context"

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
	Index(ctx context.Context, kbID string, chunks []Chunk) error
	Search(ctx context.Context, kbID, query string, k int) ([]Passage, error)
	Embedder() Embedder
}
```
