package kb

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// 摄取任务的执行阶段，对应 kb_ingest_jobs.stage。
const (
	StageParse = "parse"
	StageChunk = "chunk"
	StageEmbed = "embed"
	StageIndex = "index"
	StageDone  = "done"
)

// markDoc 将本次摄取的结果写回已有的文档记录。
func (s *Service) markDoc(ctx context.Context, documentID, status string) error {
	doc, err := s.store.GetDocument(ctx, documentID)
	if err != nil {
		return fmt.Errorf("get document %s: %w", documentID, err)
	}
	if doc == nil {
		return fmt.Errorf("document %s not found", documentID)
	}

	// 复用已查到的记录，保留来源、哈希和所属知识库。
	doc.Status = status
	if status == "processed" {
		now := time.Now()
		doc.IngestedAt = &now
	}

	return s.store.UpsertDocument(ctx, doc)
}

var ingestTracer = otel.Tracer("asterflow/kb/ingest")


func (s *Service) IngestDocument(ctx context.Context, kbID, documentID, content string) error {
	// 每次处理都创建一条任务。同一篇文档再次摄取时，documentID 相同，job.ID 不同。
	job := &domain.KbIngestJob{
		ID:        uuid.NewString(),
		KbID:      kbID,
		DocID:     documentID,
		Stage:     StageParse,
		StartedAt: time.Now(),
	}
	if err := s.store.CreateIngestJob(ctx, job); err != nil {
		return fmt.Errorf("create ingest job: %w", err)
	}

	ctx, span := ingestTracer.Start(ctx, "kb.ingest",
		trace.WithAttributes(
			attribute.String("kb.id", kbID),
			attribute.String("doc.id", documentID),
		))
	defer span.End()

	// 保留失败阶段和原始错误，便于从任务记录查到失败原因。
	fail := func(stage string, err error) error {
		msg := err.Error()
		job.Stage = stage
		job.Error = &msg
		_ = s.store.UpdateIngestJob(ctx, job)
		_ = s.markDoc(ctx, documentID, "error")
		span.RecordError(err)
		return fmt.Errorf("ingest stage %s: %w", stage, err)
	}

	// 每个阶段都更新同一条任务，同时单独记录这个阶段的耗时。
	setStage := func(stage string) trace.Span {
		job.Stage = stage
		_ = s.store.UpdateIngestJob(ctx, job)
		_, sp := ingestTracer.Start(ctx, "kb.ingest."+stage)
		return sp
	}

	// 1. parse。调用方已经读出了 Markdown 正文，这里直接交给切分阶段。
	sp := setStage(StageParse)
	parsed := content
	sp.End()

	// 2. chunk。一篇正文变成多段文本，空正文在这里结束。
	sp = setStage(StageChunk)
	texts := chunkText(parsed, s.chunkSize, s.overlap)
	sp.SetAttributes(attribute.Int("chunks", len(texts)))
	sp.End()
	if len(texts) == 0 {
		return fail(StageChunk, fmt.Errorf("文档切片为空"))
	}

	// 3. embed。整批片段一起计算，返回的向量按输入顺序排列。
	sp = setStage(StageEmbed)
	embs, err := s.retriever.Embedder().Embed(ctx, texts)
	sp.End()
	if err != nil {
		return fail(StageEmbed, err)
	}
	if len(embs) != len(texts) {
		return fail(StageEmbed, fmt.Errorf(
			"expected %d embeddings, got %d", len(texts), len(embs),
		))
	}

	// 4. index。把每段正文和它自己的向量配对，再整批替换这篇文档的索引。
	sp = setStage(StageIndex)
	chunks := make([]retriever.Chunk, len(texts))
	for i, t := range texts {
		chunks[i] = retriever.Chunk{
			ID:        fmt.Sprintf("%s#%d", documentID, i),
			DocID:     documentID,
			Ordinal:   i,
			Content:   t,
			Embedding: embs[i],
		}
	}
	err = s.retriever.Index(ctx, kbID, chunks)
	sp.End()
	if err != nil {
		return fail(StageIndex, err)
	}

	// 5. done。先记录本次任务完成，再更新文档的状态和最近摄取时间。
	job.Stage = StageDone
	now := time.Now()
	job.FinishedAt = &now
	if err := s.store.UpdateIngestJob(ctx, job); err != nil {
		return fmt.Errorf("finish ingest job: %w", err)
	}
	return s.markDoc(ctx, documentID, "processed")
}
