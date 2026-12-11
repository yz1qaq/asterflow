# 跑完一篇 Markdown 的摄取

先在 AsterFlow 根目录运行 go get go.opentelemetry.io/otel@v1.44.0 go.opentelemetry.io/otel/trace@v1.44.0，再按差异更新 service.go、cmd/server/main.go 和 ingest.go。

输入为知识库 ID、已有文档 ID 和已读取的正文。阶段变化更新同一条任务。处理中间状态沿用 Final 的尽力写入。增加向量数量保护和完成记录写入错误检查。当前启动接本地 1536 维嵌入器，工作进程与可配置供应商留给后续接线。

```diff
--- a/internal/platform/kb/service.go
+++ b/internal/platform/kb/service.go
@@ -10,6 +10,7 @@

     "github.com/google/uuid"
     "github.com/yz1qaq/asterflow/internal/domain"
+	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
 )

 type Store interface {
@@ -31,11 +32,14 @@
 var _ Store = (*PostgresStore)(nil)

 type Service struct {
-	store Store
+	store     Store
+	retriever retriever.Searcher
+	chunkSize int
+	overlap   int
 }

-func NewService(store Store) *Service {
-	return &Service{store: store}
+func NewService(store Store, searcher retriever.Searcher) *Service {
+	return &Service{store: store, retriever: searcher, chunkSize: 500, overlap: 100}
 }

 type CreateKBRequest struct {
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -25,6 +25,7 @@
     "github.com/yz1qaq/asterflow/internal/runtime/engine"
     "github.com/yz1qaq/asterflow/internal/runtime/llm"
     "github.com/yz1qaq/asterflow/internal/runtime/promptcache"
+	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
     "github.com/yz1qaq/asterflow/internal/runtime/sandbox"
     "github.com/yz1qaq/asterflow/internal/runtime/tooling"
 )
@@ -138,7 +139,9 @@
     }

     kbStore := kb.NewPostgresStore(pgstore.New(pool))
-	kbService := kb.NewService(kbStore)
+	// 本地嵌入器的输出维数与 kb_chunks.embedding 一致。
+	kbIndex := retriever.NewPgvectorRetriever(pool, retriever.NewLocalEmbedder(1536))
+	kbService := kb.NewService(kbStore, kbIndex)

     handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
         Agent:        agentService,
--- a/internal/platform/kb/ingest.go
+++ b/internal/platform/kb/ingest.go
@@ -4,6 +4,14 @@
     "context"
     "fmt"
     "time"
+
+	"github.com/google/uuid"
+	"go.opentelemetry.io/otel"
+	"go.opentelemetry.io/otel/attribute"
+	"go.opentelemetry.io/otel/trace"
+
+	"github.com/yz1qaq/asterflow/internal/domain"
+	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
 )

 // 摄取任务的执行阶段，对应 kb_ingest_jobs.stage。
@@ -34,3 +42,93 @@

     return s.store.UpsertDocument(ctx, doc)
 }
+
+var ingestTracer = otel.Tracer("asterflow/kb/ingest")
+
+func (s *Service) IngestDocument(ctx context.Context, kbID, documentID, content string) error {
+	job := &domain.KbIngestJob{
+		ID:        uuid.NewString(),
+		KbID:      kbID,
+		DocID:     documentID,
+		Stage:     StageParse,
+		StartedAt: time.Now(),
+	}
+	if err := s.store.CreateIngestJob(ctx, job); err != nil {
+		return fmt.Errorf("create ingest job: %w", err)
+	}
+
+	ctx, span := ingestTracer.Start(ctx, "kb.ingest",
+		trace.WithAttributes(attribute.String("kb.id", kbID), attribute.String("doc.id", documentID)))
+	defer span.End()
+
+	fail := func(stage string, err error) error {
+		msg := err.Error()
+		job.Stage = stage
+		job.Error = &msg
+		_ = s.store.UpdateIngestJob(ctx, job)
+		_ = s.markDoc(ctx, documentID, "error")
+		span.RecordError(err)
+		return fmt.Errorf("ingest stage %s: %w", stage, err)
+	}
+
+	// 阶段写入同一条 job；每个阶段的耗时由子 span 记录。
+	setStage := func(stage string) trace.Span {
+		job.Stage = stage
+		_ = s.store.UpdateIngestJob(ctx, job)
+		_, sp := ingestTracer.Start(ctx, "kb.ingest."+stage)
+		return sp
+	}
+
+	// 1) parse：当前接收 Markdown 和纯文本。
+	sp := setStage(StageParse)
+	parsed := content
+	sp.End()
+
+	// 2) chunk
+	sp = setStage(StageChunk)
+	texts := chunkText(parsed, s.chunkSize, s.overlap)
+	sp.SetAttributes(attribute.Int("chunks", len(texts)))
+	sp.End()
+	if len(texts) == 0 {
+		return fail(StageChunk, fmt.Errorf("文档切片为空"))
+	}
+
+	// 3) embed
+	sp = setStage(StageEmbed)
+	embs, err := s.retriever.Embedder().Embed(ctx, texts)
+	sp.End()
+	if err != nil {
+		return fail(StageEmbed, err)
+	}
+
+	if len(embs) != len(texts) {
+		return fail(StageEmbed, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(embs)))
+	}
+
+	// 4) index：第 i 个片段只与第 i 个向量配对。
+	sp = setStage(StageIndex)
+	chunks := make([]retriever.Chunk, len(texts))
+	for i, t := range texts {
+		chunks[i] = retriever.Chunk{
+			ID:        fmt.Sprintf("%s#%d", documentID, i),
+			DocID:     documentID,
+			Ordinal:   i,
+			Content:   t,
+			Embedding: embs[i],
+		}
+	}
+	err = s.retriever.Index(ctx, kbID, chunks)
+	sp.End()
+	if err != nil {
+		return fail(StageIndex, err)
+	}
+
+	// 5) done
+	job.Stage = StageDone
+	now := time.Now()
+	job.FinishedAt = &now
+	if err := s.store.UpdateIngestJob(ctx, job); err != nil {
+		return fmt.Errorf("finish ingest job: %w", err)
+	}
+	return s.markDoc(ctx, documentID, "processed")
+}
```
