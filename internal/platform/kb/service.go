package kb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
)

type Store interface {
	CreateKB(ctx context.Context, kb *domain.KnowledgeBase) error
	GetKB(ctx context.Context, kbID string) (*domain.KnowledgeBase, error)
	ListKBs(ctx context.Context, workspaceID string) ([]*domain.KnowledgeBase, error)

	UpsertConnector(ctx context.Context, c *domain.ConnectorInstance) error
	ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error)

	GetDocument(ctx context.Context, docID string) (*domain.KbDocument, error)
	UpsertDocument(ctx context.Context, doc *domain.KbDocument) error
	MarkDocumentIngestFailed(ctx context.Context, docID, contentHash string) error
	ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error)

	CreateIngestJob(ctx context.Context, job *domain.KbIngestJob) error
	UpdateIngestJob(ctx context.Context, job *domain.KbIngestJob) error
	ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error)
}

var ErrInvalidArgument = errors.New("invalid knowledge base argument")

var _ Store = (*PostgresStore)(nil)

// TaskEnqueuer 只描述同步文档时需要的投递操作。
type TaskEnqueuer interface {
	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
}

type Service struct {
	store                Store
	retriever            retriever.Searcher
	enqueuer             TaskEnqueuer
	chunkSize            int
	overlap              int
	markdownAllowedRoots []string
}

func NewService(store Store, searcher retriever.Searcher, enqueuer TaskEnqueuer) *Service {
	return &Service{
		store:     store,
		retriever: searcher,
		enqueuer:  enqueuer,
		chunkSize: 500,
		overlap:   100,
	}
}

type CreateKBRequest struct {
	WorkspaceID    string `json:"-"`
	CreatedBy      string `json:"-"`
	Name           string `json:"name"`
	EmbeddingModel string `json:"embedding_model"`
}

func (s *Service) CreateKB(ctx context.Context, req CreateKBRequest) (*domain.KnowledgeBase, error) {
	// 先校验创建所需的信息，通过后再生成 ID 和写库。
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, fmt.Errorf("%w: knowledge base name is required", ErrInvalidArgument)
	}
	if strings.TrimSpace(req.WorkspaceID) == "" {
		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
	}
	if strings.TrimSpace(req.CreatedBy) == "" {
		return nil, fmt.Errorf("%w: creator id is required", ErrInvalidArgument)
	}

	// 创建时统一生成 ID 和初始状态，调用者只提供业务输入。
	now := time.Now()
	base := &domain.KnowledgeBase{
		ID:             uuid.NewString(),
		WorkspaceID:    req.WorkspaceID,
		Name:           req.Name,
		ChunkingConfig: `{"size":500,"overlap":100}`,
		EmbeddingModel: req.EmbeddingModel,
		Status:         "active",
		CreatedBy:      req.CreatedBy,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	// 只有持久化成功，才把这个新知识库交给调用方。
	if err := s.store.CreateKB(ctx, base); err != nil {
		return nil, fmt.Errorf("persist knowledge base: %w", err)
	}
	return base, nil
}

func (s *Service) ListKBs(ctx context.Context, workspaceID string) ([]*domain.KnowledgeBase, error) {
	// 列表必须限定到一个明确的工作空间。
	if strings.TrimSpace(workspaceID) == "" {
		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
	}

	return s.store.ListKBs(ctx, workspaceID)
}

// 把路径保存为来源配置
func (s *Service) AddMarkdownFolder(ctx context.Context, kbID, rootPath string) (*domain.ConnectorInstance, error) {
	if strings.TrimSpace(rootPath) == "" {
		return nil, fmt.Errorf("%w: root path is required", ErrInvalidArgument)
	}
	if err := uuid.Validate(kbID); err != nil {
		return nil, fmt.Errorf("%w: invalid kb id", ErrInvalidArgument)
	}
	if _, err := s.store.GetKB(ctx, kbID); err != nil {
		return nil, fmt.Errorf("get kb: %w", err)
	}
	config, err := json.Marshal(map[string]string{"root_path": rootPath})
	if err != nil {
		return nil, fmt.Errorf("encode markdown folder config: %w", err)
	}
	source := &domain.ConnectorInstance{
		ID:            uuid.NewString(),
		KbID:          kbID,
		ConnectorKind: "markdown_folder",
		ConfigJSON:    string(config),
		CreatedAt:     time.Now(),
	}
	if err := s.store.UpsertConnector(ctx, source); err != nil {
		return nil, fmt.Errorf("save markdown folder: %w", err)
	}
	return source, nil
}

func (s *Service) EnsureKBWorkspace(ctx context.Context, kbID, workspaceID string) error {
	ok, err := s.KBExists(ctx, workspaceID, kbID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrKBNotFound
	}
	return nil
}

// KBExists 供 Agent 配置版本时检查知识库归属。
func (s *Service) KBExists(ctx context.Context, workspaceID, kbID string) (bool, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return false, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
	}
	if err := uuid.Validate(kbID); err != nil {
		return false, fmt.Errorf("%w: invalid kb id", ErrInvalidArgument)
	}

	// 查到记录后，用数据库中实际保存的空间 ID 判断归属。
	base, err := s.store.GetKB(ctx, kbID)
	if err != nil {
		return false, fmt.Errorf("get kb: %w", err)
	}
	return base.WorkspaceID == workspaceID, nil
}

func (s *Service) ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error) {
	return s.store.ListConnectors(ctx, kbID)
}

func (s *Service) ListDocuments(ctx context.Context, kbID string) ([]*domain.KbDocument, error) {
	return s.store.ListDocuments(ctx, kbID)
}

func (s *Service) ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error) {
	return s.store.ListIngestJobs(ctx, kbID)
}

// SearchMode 为知识库查询选择检索方式，调用方统一接收 Passage。
func (s *Service) SearchMode(
	ctx context.Context, kbID, query string, k int, mode string,
) ([]retriever.Passage, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("%w: query is required", ErrInvalidArgument)
	}
	if k <= 0 {
		k = 5
	}
	if mode == "" {
		mode = retriever.ModeHybrid
	}

	// 实际检索器支持按模式查询时，把 mode 交给它。
	if ms, ok := s.retriever.(retriever.ModeSearcher); ok {
		return ms.SearchMode(ctx, kbID, query, k, mode)
	}
	return s.retriever.Search(ctx, kbID, query, k)
}
