# G10 枚举 Markdown 来源文档

候选代码，学员手写。固定 Final 的元数据、接口、递归枚举及 SHA-256，不分页。目录返回 nil 时继续遍历其子项，过滤仅保留普通 Markdown 文件。本批未实现 FetchDocument，下批接上。临时目录已验证子目录 .MD、忽略 txt 和符号链接、内容变化及取消。

## internal/connector/connector.go

```go
package connector

import (
	"context"
	"io"
	"time"
)

// DocMeta 是一份文档的元信息。Hash 用来在 KB 端判断是否需要重新 ingest。
type DocMeta struct {
	ID        string
	Title     string
	UpdatedAt time.Time
	Hash      string
}

// Connector 是可插拔的数据源接入抽象。
type Connector interface {
	Name() string
	// ListDocuments 返回当前游标之后的批量文档元信息（增量）。
	ListDocuments(ctx context.Context, cursor string) (docs []DocMeta, nextCursor string, err error)
	// FetchDocument 取一份文档的内容。
	FetchDocument(ctx context.Context, docID string) (io.ReadCloser, error)
}
```

## internal/connector/markdown_folder/connector.go

```go
package markdown_folder

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yz1qaq/asterflow/internal/connector"
)

// Connector 表示一个本地 Markdown 目录。
type Connector struct {
	rootPath string
}

// New 创建一个 markdown_folder connector。
func New(rootPath string) *Connector {
	return &Connector{rootPath: rootPath}
}

func (c *Connector) Name() string { return "markdown_folder" }

// ListDocuments 遍历根目录下所有 .md 文件。文件夹通常不大，一次 list 全量返回，
// 不用游标分页（cursor 始终返回空）。
func (c *Connector) ListDocuments(ctx context.Context, _ string) ([]connector.DocMeta, string, error) {
	var docs []connector.DocMeta
	err := filepath.WalkDir(c.rootPath, func(path string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := fileHash(path)
		if err != nil {
			return err
		}
		docs = append(docs, connector.DocMeta{
			ID:        path,
			Title:     filepath.Base(path),
			UpdatedAt: info.ModTime(),
			Hash:      h,
		})
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("walk markdown folder: %w", err)
	}
	return docs, "", nil
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// 按文件的原始字节计算摘要，无需一次性加载整篇正文。
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
```
