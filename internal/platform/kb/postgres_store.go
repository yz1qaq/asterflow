package kb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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

// 创建KB
func (s *PostgresStore) CreateKB(ctx context.Context, kb *domain.KnowledgeBase) error {
	id, err := uuid.Parse(kb.ID)
	if err != nil {
		return fmt.Errorf("parse kb id :%w", err)
	}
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

// 把数据库行转换回业务对象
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
	// ID 格式正确但没有匹配记录，调用方可以单独处理。
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrKBNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get kb: %w", err)
	}
	return kbFromRow(row), nil
}

// 按照工作空间返回所有kb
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

func (s *PostgresStore) UpsertConnector(ctx context.Context, c *domain.ConnectorInstance) error {
	id, err := uuid.Parse(c.ID)
	if err != nil {
		return fmt.Errorf("parse connector id: %w", err)
	}
	kbID, err := uuid.Parse(c.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}

	// 没有同步时间时保留零值，pgx 会把它写成 SQL NULL。
	var lastSync pgtype.Timestamptz
	if c.LastSyncAt != nil {
		lastSync = pgtype.Timestamptz{Time: *c.LastSyncAt, Valid: true}
	}
	err = s.q.UpsertConnector(ctx, pgstore.UpsertConnectorParams{
		ID:            id,
		KbID:          kbID,
		ConnectorKind: c.ConnectorKind,
		ConfigJson:    cmp.Or(c.ConfigJSON, "{}"),
		Cursor:        c.Cursor,
		LastSyncAt:    lastSync,
	})
	if err != nil {
		return fmt.Errorf("upsert connector: %w", err)
	}
	return nil
}

func connectorFromRow(row pgstore.ConnectorInstance) *domain.ConnectorInstance {
	c := &domain.ConnectorInstance{
		ID:            row.ID.String(),
		KbID:          row.KbID.String(),
		ConnectorKind: row.ConnectorKind,
		ConfigJSON:    row.ConfigJson,
		Cursor:        row.Cursor,
		CreatedAt:     row.CreatedAt,
	}

	// 只有数据库里有时间，业务对象才携带 last_sync_at。
	if row.LastSyncAt.Valid {
		c.LastSyncAt = &row.LastSyncAt.Time
	}
	return c
}

func (s *PostgresStore) ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}
	rows, err := s.q.ListConnectors(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list connectors: %w", err)
	}

	// 没有绑定来源时返回空列表，HTTP 层可直接编码为 []。
	items := make([]*domain.ConnectorInstance, 0, len(rows))
	for _, row := range rows {
		items = append(items, connectorFromRow(row))
	}
	return items, nil
}

func docFromRow(row pgstore.KbDocument) *domain.KbDocument {
	doc := &domain.KbDocument{
		ID:             row.ID.String(),
		KbID:           row.KbID.String(),
		SourceType:     row.SourceType,
		SourceURI:      row.SourceUri,
		Hash:           row.Hash,
		Classification: row.Classification,
		Status:         row.Status,
		CreatedAt:      row.CreatedAt,
	}

	// 数据库为 NULL 时保留 nil，表示尚无摄取时间。
	if row.IngestedAt.Valid {
		doc.IngestedAt = &row.IngestedAt.Time
	}
	return doc
}

func (s *PostgresStore) GetDocument(ctx context.Context, docID string) (*domain.KbDocument, error) {
	id, err := uuid.Parse(docID)
	if err != nil {
		return nil, fmt.Errorf("parse document id: %w", err)
	}

	row, err := s.q.GetDocument(ctx, id)
	// 首次同步时没有旧记录，调用方可以继续读取来源文件。
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	return docFromRow(row), nil
}

func (s *PostgresStore) UpsertDocument(ctx context.Context, doc *domain.KbDocument) error {
	id, err := uuid.Parse(doc.ID)
	if err != nil {
		return fmt.Errorf("parse document id: %w", err)
	}
	kbID, err := uuid.Parse(doc.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}

	// 文档刚进入 pending 时还没有完成时间，零值会写成 SQL NULL。
	var ingestedAt pgtype.Timestamptz
	if doc.IngestedAt != nil {
		ingestedAt = pgtype.Timestamptz{Time: *doc.IngestedAt, Valid: true}
	}

	err = s.q.UpsertDocument(ctx, pgstore.UpsertDocumentParams{
		ID:             id,
		KbID:           kbID,
		SourceType:     doc.SourceType,
		SourceUri:      doc.SourceURI,
		Hash:           doc.Hash,
		Classification: cmp.Or(doc.Classification, "internal"),
		Status:         cmp.Or(doc.Status, "pending"),
		IngestedAt:     ingestedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert document: %w", err)
	}
	return nil
}

func (s *PostgresStore) ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}

	rows, err := s.q.ListDocuments(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}

	// 逐行转换为业务对象。没有记录时也返回空切片，JSON 会编码成 []。
	docs := make([]*domain.KbDocument, 0, len(rows))
	for _, row := range rows {
		docs = append(docs, docFromRow(row))
	}
	return docs, nil
}

func textFromStrPtr(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func tsFromPtr(p *time.Time) pgtype.Timestamptz {
	if p == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *p, Valid: true}
}

func (s *PostgresStore) CreateIngestJob(ctx context.Context, job *domain.KbIngestJob) error {
	id, err := uuid.Parse(job.ID)
	if err != nil {
		return fmt.Errorf("parse job id: %w", err)
	}
	kbID, err := uuid.Parse(job.KbID)
	if err != nil {
		return fmt.Errorf("parse kb id: %w", err)
	}
	docID, err := uuid.Parse(job.DocID)
	if err != nil {
		return fmt.Errorf("parse doc id: %w", err)
	}

	// SQL 显式插入 started_at，调用方未提供时间时在这里补齐。
	started := job.StartedAt
	if started.IsZero() {
		started = time.Now()
	}

	if err := s.q.CreateIngestJob(ctx, pgstore.CreateIngestJobParams{
		ID:         id,
		KbID:       kbID,
		DocID:      docID,
		Stage:      cmp.Or(job.Stage, "queued"),
		Retries:    int32(job.Retries),
		Error:      textFromStrPtr(job.Error),
		StartedAt:  started,
		FinishedAt: tsFromPtr(job.FinishedAt),
	}); err != nil {
		return fmt.Errorf("create ingest job: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpdateIngestJob(ctx context.Context, job *domain.KbIngestJob) error {
	// 同一篇文档可处理多次，这里用本次任务 ID 定位。
	id, err := uuid.Parse(job.ID)
	if err != nil {
		return fmt.Errorf("parse job id: %w", err)
	}

	if err := s.q.UpdateIngestJob(ctx, pgstore.UpdateIngestJobParams{
		ID:         id,
		Stage:      job.Stage,
		Retries:    int32(job.Retries),
		Error:      textFromStrPtr(job.Error),
		FinishedAt: tsFromPtr(job.FinishedAt),
	}); err != nil {
		return fmt.Errorf("update ingest job: %w", err)
	}
	return nil
}

func ingestJobFromRow(row pgstore.KbIngestJob) *domain.KbIngestJob {
	job := &domain.KbIngestJob{
		ID:        row.ID.String(),
		KbID:      row.KbID.String(),
		DocID:     row.DocID.String(),
		Stage:     row.Stage,
		Retries:   int(row.Retries),
		StartedAt: row.StartedAt,
	}

	// 分别恢复两个可空字段，保留数据库中 NULL 的含义。
	if row.Error.Valid {
		job.Error = &row.Error.String
	}
	if row.FinishedAt.Valid {
		job.FinishedAt = &row.FinishedAt.Time
	}
	return job
}

func (s *PostgresStore) ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error) {
	id, err := uuid.Parse(kbID)
	if err != nil {
		return nil, fmt.Errorf("parse kb id: %w", err)
	}
	rows, err := s.q.ListIngestJobs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list ingest jobs: %w", err)
	}

	// 保留 SQL 按 started_at 返回的顺序；没有任务时返回空列表。
	jobs := make([]*domain.KbIngestJob, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, ingestJobFromRow(row))
	}
	return jobs, nil
}

// 旧任务失败时只记录它自己的错误，不能改写新版或已成功的文档。
func (s *PostgresStore) MarkDocumentIngestFailed(ctx context.Context, docID, contentHash string) error {
	id, err := uuid.Parse(docID)
	if err != nil {
		return fmt.Errorf("parse doc id: %w", err)
	}
	return s.q.MarkDocumentIngestFailed(ctx, pgstore.MarkDocumentIngestFailedParams{ID: id, Hash: contentHash})
}
