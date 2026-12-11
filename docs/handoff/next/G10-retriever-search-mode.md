# 在 Go 检索器中按模式选择查询

从 pgvector.go 的 Search 提取 queryVector；在同包中新建 mode.go 并按差异写入完整内容。

对应固定 Final 的 ModeSearcher、SearchMode、bm25Only、vectorOnly；项目沿用 sqlc 查询，并复用已有向量形状校验。下一节接 kb.Service 和 API。

```diff
--- a/internal/runtime/retriever/pgvector.go
+++ b/internal/runtime/retriever/pgvector.go
@@ -114,19 +114,15 @@
         return nil, fmt.Errorf("parse kb id: %w", err)
     }

-	// 查询和入库共用嵌入器。这里只传一个问题，应当得到一条向量。
-	vectors, err := r.embedder.Embed(ctx, []string{query})
+	queryVector, err := r.queryVector(ctx, query)
     if err != nil {
-		return nil, fmt.Errorf("embed query: %w", err)
-	}
-	if len(vectors) != 1 || len(vectors[0]) != r.embedder.Dim() {
-		return nil, fmt.Errorf("unexpected query embedding shape")
+		return nil, err
     }

     rows, err := pgstore.New(r.db).SearchHybridChunks(ctx, pgstore.SearchHybridChunksParams{
         KbID:        id,
         QueryText:   query,
-		QueryVector: vectorLiteral(vectors[0]),
+		QueryVector: queryVector,
         TopK:        int64(topK),
     })
     if err != nil {
@@ -145,3 +141,16 @@
     }
     return passages, nil
 }
+
+// queryVector 把一个问题转成 pgvector 查询参数。
+func (r *PgvectorRetriever) queryVector(ctx context.Context, query string) (string, error) {
+	vectors, err := r.embedder.Embed(ctx, []string{query})
+	if err != nil {
+		return "", fmt.Errorf("embed query: %w", err)
+	}
+	// 本次只提交一个问题，返回的唯一向量应与嵌入器维数一致。
+	if len(vectors) != 1 || len(vectors[0]) != r.embedder.Dim() {
+		return "", fmt.Errorf("unexpected query embedding shape")
+	}
+	return vectorLiteral(vectors[0]), nil
+}
--- /dev/null
+++ b/internal/runtime/retriever/mode.go
@@ -0,0 +1,84 @@
+package retriever
+
+import (
+	"context"
+	"fmt"
+
+	"github.com/google/uuid"
+	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
+)
+
+const (
+	ModeBM25   = "bm25"
+	ModeVector = "vector"
+	ModeHybrid = "hybrid"
+)
+
+type ModeSearcher interface {
+	SearchMode(ctx context.Context, kbID, query string, k int, mode string) ([]Passage, error)
+}
+
+var _ ModeSearcher = (*PgvectorRetriever)(nil)
+
+func (r *PgvectorRetriever) SearchMode(ctx context.Context, kbID, query string, k int, mode string) ([]Passage, error) {
+	if k <= 0 {
+		k = 5
+	}
+	switch mode {
+	case ModeBM25:
+		return r.bm25Only(ctx, kbID, query, k)
+	case ModeVector:
+		return r.vectorOnly(ctx, kbID, query, k)
+	default:
+		// 沿用 Final：hybrid、空值和未知值都交给现有的混合检索。
+		return r.Search(ctx, kbID, query, k)
+	}
+}
+
+func (r *PgvectorRetriever) bm25Only(ctx context.Context, kbID, query string, k int) ([]Passage, error) {
+	id, err := uuid.Parse(kbID)
+	if err != nil {
+		return nil, fmt.Errorf("parse kb id: %w", err)
+	}
+	// 全文检索直接使用问题原文。
+	rows, err := pgstore.New(r.db).SearchKeywordChunks(ctx, pgstore.SearchKeywordChunksParams{
+		KbID: id, QueryText: query, TopK: int64(k),
+	})
+	if err != nil {
+		return nil, fmt.Errorf("keyword search: %w", err)
+	}
+	passages := make([]Passage, 0, len(rows))
+	for _, row := range rows {
+		passages = append(passages, Passage{
+			ChunkID: row.ChunkID.String(), DocID: row.DocID.String(),
+			Text: row.Content, Score: row.Score,
+		})
+	}
+	return passages, nil
+}
+
+func (r *PgvectorRetriever) vectorOnly(ctx context.Context, kbID, query string, k int) ([]Passage, error) {
+	id, err := uuid.Parse(kbID)
+	if err != nil {
+		return nil, fmt.Errorf("parse kb id: %w", err)
+	}
+	// 问题和已入库的片段使用同一个嵌入器。
+	vector, err := r.queryVector(ctx, query)
+	if err != nil {
+		return nil, err
+	}
+	rows, err := pgstore.New(r.db).SearchVectorChunks(ctx, pgstore.SearchVectorChunksParams{
+		KbID: id, QueryVector: vector, TopK: int64(k),
+	})
+	if err != nil {
+		return nil, fmt.Errorf("vector search: %w", err)
+	}
+	passages := make([]Passage, 0, len(rows))
+	for _, row := range rows {
+		passages = append(passages, Passage{
+			ChunkID: row.ChunkID.String(), DocID: row.DocID.String(),
+			Text: row.Content, Score: row.Score,
+		})
+	}
+	return passages, nil
+}
```
