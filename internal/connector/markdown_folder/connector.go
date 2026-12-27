package markdownfolder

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

type Connector struct {
	rootPath string
}

var _ connector.Connector = (*Connector)(nil)

func New(rootPath string) *Connector {
	return &Connector{rootPath: rootPath}
}

func (c *Connector) Name() string {
	return "markdown_folder"
}

func (c *Connector) ListDocuments(ctx context.Context, _ string) ([]connector.DocMeta, string, error) {
	var docs []connector.DocMeta
	err := filepath.WalkDir(c.rootPath, func(path string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		// 仅收集普通 Markdown 文件；目录本身不入列表，仍继续遍历其子项。
		if !d.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hash, err := fileHash(path)
		if err != nil {
			return err
		}
		docs = append(docs, connector.DocMeta{
			ID:        path,
			Title:     filepath.Base(path),
			UpdatedAt: info.ModTime(),
			Hash:      hash,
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

func (c *Connector) FetchDocument(ctx context.Context, docID string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// ListDocuments 把遍历得到的路径存进 ID，直接解析它即可。
	docPath, err := filepath.Abs(docID)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(c.rootPath)
	if err != nil {
		return nil, err
	}
	// 先解析符号链接，再按真实位置判断文档是否属于这个来源。
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	docPath, err = filepath.EvalSymlinks(docPath)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, docPath)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, fmt.Errorf("document %q outside connector root or points to root", docID)
	}

	// 调用方还要从文件读取正文，由调用方负责关闭。
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return nil, err
	}
	return f, nil

}
