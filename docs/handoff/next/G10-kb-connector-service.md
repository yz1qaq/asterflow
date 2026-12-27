# G10 Markdown 来源配置服务

在 internal/platform/kb/service.go 导入 encoding/json，在 ListKBs 后追加以下三个函数。固定 Final 的 AddMarkdownFolder 是独立的绑定方法，没有 HTTP 调用方；对外的目录同步会单独走根目录校验。来源列表的 HTTP 调用顺序是 EnsureKBWorkspace → ListConnectors。候选已与学员保存的 PostgresStore 在隔离 PostgreSQL 验证；正式代码待学员保存。下步接列表 Handler、路由及错误映射。

```go
// AddMarkdownFolder 保存目录来源配置。调用方提供已有知识库的 ID 和服务器目录。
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

	// 路径可能包含引号或反斜杠，交给 JSON 编码器处理。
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

// EnsureKBWorkspace 供按知识库 ID 操作的 HTTP 入口检查资源归属。
func (s *Service) EnsureKBWorkspace(ctx context.Context, kbID, workspaceID string) error {
	if strings.TrimSpace(workspaceID) == "" {
		return fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
	}
	if err := uuid.Validate(kbID); err != nil {
		return fmt.Errorf("%w: invalid kb id", ErrInvalidArgument)
	}
	base, err := s.store.GetKB(ctx, kbID)
	if err != nil {
		return fmt.Errorf("get kb: %w", err)
	}
	// 对当前空间而言，另一个空间的知识库也不可见。
	if base.WorkspaceID != workspaceID {
		return ErrKBNotFound
	}
	return nil
}

func (s *Service) ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error) {
	return s.store.ListConnectors(ctx, kbID)
}
```
