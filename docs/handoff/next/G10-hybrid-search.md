# 混合检索

在 kb.sql 末尾追加查询，运行 make sqlc-generate，再在 internal/runtime/retriever/pgvector.go 末尾追加接口断言和 Search。 候选通过独立 PG 与固定测试向量验证双路排名、知识库过滤和 topK，待学员保存。

```sql
-- name: SearchHybridChunks :many
WITH lexical AS (
    SELECT c.id, row_number() OVER (
        ORDER BY ts_rank_cd(c.tsv, plainto_tsquery('simple', sqlc.arg(query_text)::text)) DESC, c.id
    ) AS rk
    FROM kb_chunks AS c
    WHERE c.kb_id = sqlc.arg(kb_id)::uuid
      AND c.tsv @@ plainto_tsquery('simple', sqlc.arg(query_text)::text)
    ORDER BY rk
    LIMIT 50
), semantic AS (
    SELECT c.id, row_number() OVER (
        ORDER BY c.embedding <=> sqlc.arg(query_vector)::text::vector
    ) AS rk
    FROM kb_chunks AS c
    WHERE c.kb_id = sqlc.arg(kb_id)::uuid AND c.embedding IS NOT NULL
    ORDER BY c.embedding <=> sqlc.arg(query_vector)::text::vector
    LIMIT 50
), ranks AS (
    SELECT id, rk FROM lexical
    UNION ALL
    SELECT id, rk FROM semantic
), fused AS (
    SELECT ranks.id, sum(1.0 / (60.0 + ranks.rk))::float8 AS score
    FROM ranks
    GROUP BY ranks.id
)
SELECT c.id AS chunk_id, c.doc_id, c.content, fused.score::float8 AS score
FROM fused JOIN kb_chunks AS c ON c.id = fused.id
ORDER BY fused.score DESC, c.id
LIMIT sqlc.arg(top_k)::bigint;
```

```go
var _ Searcher = (*PgvectorRetriever)(nil)

func (r *PgvectorRetriever) Search(ctx context.Context, kbID, query string, topK int) ([]Passage, error) {
	if topK <= 0 {
		topK = 5
	}
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	// 查询和入库共用嵌入器。这里只传一个问题，应当得到一条向量。
	vectors, err := r.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vectors) != 1 || len(vectors[0]) != r.embedder.Dim() {
		return nil, fmt.Errorf("unexpected query embedding shape")
	}

	rows, err := pgstore.New(r.db).SearchHybridChunks(ctx, pgstore.SearchHybridChunksParams{
		KbID:        id,
		QueryText:   query,
		QueryVector: vectorLiteral(vectors[0]),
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
```
