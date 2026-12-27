//谁拿到文件句柄，谁读取正文，又在哪里关闭它？

package kb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yz1qaq/asterflow/internal/connector"
	markdownfolder "github.com/yz1qaq/asterflow/internal/connector/markdown_folder"
	"github.com/yz1qaq/asterflow/internal/domain"
)

const maxDocumentBytes = 10 << 20

func readDocument(ctx context.Context, conn connector.Connector, docID string) ([]byte, error) {
	rc, err := conn.FetchDocument(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("fetch document %s: %w", docID, err)
	}

	// 多读一个字节，用来区分“刚好达到上限”和“超过上限”。
	content, readErr := io.ReadAll(io.LimitReader(rc, maxDocumentBytes+1))
	// 每篇读完就关闭，即使读取失败也要释放句柄。
	closeErr := rc.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read document %s: %w", docID, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close document %s: %w", docID, closeErr)
	}
	if len(content) > maxDocumentBytes {
		return nil, fmt.Errorf("document %s exceeds %d bytes", docID, maxDocumentBytes)
	}
	return content, nil
}

// docID 让同一知识库中的同一来源在多次同步时定位到同一行。
func docID(kbID, sourceURI string) string {
	// 用零字节分隔两个字段，保留它们各自的边界。
	sum := sha256.Sum256([]byte(kbID + "\x00" + sourceURI))
	return hex.EncodeToString(sum[:16])
}

type SyncResult struct {
	Listed   int `json:"listed"`
	Ingested int `json:"ingested"`
	Skipped  int `json:"skipped"`
}

func (s *Service) SyncMarkdownFolder(ctx context.Context, kbID, rootPath string) (*SyncResult, error) {
	// 连接器负责访问文件，通用同步流程负责判断和投递。
	return s.syncConnector(ctx, kbID, markdownfolder.New(rootPath))
}

// 逐篇判断,保存后投递
func (s *Service) syncConnector(ctx context.Context, kbID string, conn connector.Connector) (*SyncResult, error) {
	if _, err := s.store.GetKB(ctx, kbID); err != nil {
		return nil, fmt.Errorf("get kb: %w", err)
	}

	// 当前 Markdown 连接器一次返回全部文档，下一页游标为空。
	metas, _, err := conn.ListDocuments(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	result := &SyncResult{Listed: len(metas)}

	for _, meta := range metas {
		if err := ctx.Err(); err != nil {
			return result, err
		}

		id := docID(kbID, meta.ID)
		existing, err := s.store.GetDocument(ctx, id)
		if err != nil {
			return result, fmt.Errorf("get document %s: %w", meta.ID, err)
		}

		// 上一次处理成功且内容未变，才能复用已有索引。
		if existing != nil && existing.Hash == meta.Hash && existing.Status == "processed" {
			result.Skipped++
			continue
		}

		content, err := readDocument(ctx, conn, meta.ID)
		if err != nil {
			return result, err
		}
		// 队列以 JSON 传输字符串；哈希须对应实际投递的 UTF-8 正文。
		if !utf8.Valid(content) {
			return result, fmt.Errorf("document %s must contain UTF-8 Markdown", meta.ID)
		}
		doc := &domain.KbDocument{
			ID:             id,
			KbID:           kbID,
			SourceURI:      meta.ID,
			SourceType:     "connector",
			Hash:           fmt.Sprintf("%x", sha256.Sum256(content)),
			Classification: "internal",
			Status:         "pending",
			CreatedAt:      time.Now(),
		}

		// 先保存 pending 文档，worker 处理时才能按这个 ID 查到记录。
		if err := s.store.UpsertDocument(ctx, doc); err != nil {
			return result, fmt.Errorf("upsert document %s: %w", meta.ID, err)
		}

		if s.enqueuer != nil {
			task, err := NewIngestTask(IngestPayload{
				KbID:       kbID,
				DocumentID: id,
				Content:    string(content),
			})
			if err != nil {
				return result, fmt.Errorf("build ingest task %s: %w", meta.ID, err)
			}
			if _, err := s.enqueuer.Enqueue(task); err != nil {
				return result, fmt.Errorf("enqueue ingest %s: %w", meta.ID, err)
			}
		} else {
			// Final 的进程内路径，与 worker 共用同一套摄取实现。
			if err := s.IngestDocument(ctx, kbID, id, string(content)); err != nil {
				return result, fmt.Errorf("ingest document %s: %w", meta.ID, err)
			}
		}
		result.Ingested++
	}
	return result, nil
}

// ConfigureMarkdownAllowedRoots 在启动阶段设置可供同步的根目录。
func (s *Service) ConfigureMarkdownAllowedRoots(roots []string) {
	s.markdownAllowedRoots = append([]string(nil), roots...)
}

func (s *Service) allowedMarkdownRoot(requested string) (string, error) {
	if len(s.markdownAllowedRoots) == 0 {
		return "", fmt.Errorf("%w: no markdown directory configured", ErrInvalidArgument)
	}
	if strings.TrimSpace(requested) == "" {
		return "", fmt.Errorf("%w: markdown directory is required", ErrInvalidArgument)
	}

	// 先解析请求路径的真实位置，再与每个允许目录比较。
	abs, err := filepath.Abs(requested)
	if err != nil {
		return "", fmt.Errorf("resolve markdown directory: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: markdown directory does not exist", ErrInvalidArgument)
	}
	if err != nil {
		return "", fmt.Errorf("resolve markdown directory: %w", err)
	}

	for _, root := range s.markdownAllowedRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootReal, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			continue
		}

		// "." 表示允许目录自身；其子目录也可同步。
		rel, err := filepath.Rel(rootReal, real)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		info, err := os.Stat(real)
		if err != nil {
			return "", fmt.Errorf("stat markdown directory: %w", err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%w: expected a markdown directory", ErrInvalidArgument)
		}
		return real, nil
	}
	return "", fmt.Errorf("%w: markdown directory is not allowed", ErrInvalidArgument)
}

func (s *Service) SyncMarkdownFolderAllowed(
	ctx context.Context,
	kbID, rootPath string,
) (*SyncResult, error) {
	resolved, err := s.allowedMarkdownRoot(rootPath)
	if err != nil {
		return nil, err
	}

	// 后续枚举文件时统一使用经过校验的真实目录。
	return s.SyncMarkdownFolder(ctx, kbID, resolved)
}
