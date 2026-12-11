package connector

import (
	"context"
	"io"
	"time"
)

// DocMeta 是来源文档的元数据，供知识库服务判断是否需要重新处理。
type DocMeta struct {
	ID        string
	Title     string
	UpdatedAt time.Time
	Hash      string
}

type Connector interface {
	Name() string
	ListDocuments(ctx context.Context, cursor string) (docs []DocMeta, nextCursor string, err error)
	FetchDocument(ctx context.Context, docID string) (io.ReadCloser, error)
}
