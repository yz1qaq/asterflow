# 在同步前检查服务端允许访问的 Markdown 目录

在 internal/platform/kb/service.go 的 Service 增加 markdownAllowedRoots；在 sync.go 增加三个标准库 import，并在 syncConnector 后追加三个方法。

对应固定 Final 的 ConfigureMarkdownAllowedRoots、allowedMarkdownRoot 与 SyncMarkdownFolderAllowed。沿用本仓库已用的 filepath.IsLocal；跳过空配置项，明确检查请求目标为目录。配置读取和 HTTP 路由后续接线。

```diff
--- a/internal/platform/kb/service.go
+++ b/internal/platform/kb/service.go
@@ -46,6 +46,7 @@
     enqueuer  TaskEnqueuer
     chunkSize int
     overlap   int
+	markdownAllowedRoots []string
 }

 func NewService(store Store, searcher retriever.Searcher, enqueuer TaskEnqueuer) *Service {
--- a/internal/platform/kb/sync.go
+++ b/internal/platform/kb/sync.go
@@ -8,6 +8,9 @@
     "encoding/hex"
     "fmt"
     "io"
+	"os"
+	"path/filepath"
+	"strings"
     "time"

     "github.com/yz1qaq/asterflow/internal/connector"
@@ -129,3 +132,66 @@
     }
     return result, nil
 }
+
+// ConfigureMarkdownAllowedRoots 在启动阶段设置可供同步的根目录。
+func (s *Service) ConfigureMarkdownAllowedRoots(roots []string) {
+	s.markdownAllowedRoots = append([]string(nil), roots...)
+}
+
+func (s *Service) allowedMarkdownRoot(requested string) (string, error) {
+	if len(s.markdownAllowedRoots) == 0 {
+		return "", fmt.Errorf("%w: no markdown directory configured", ErrInvalidArgument)
+	}
+	if strings.TrimSpace(requested) == "" {
+		return "", fmt.Errorf("%w: markdown directory is required", ErrInvalidArgument)
+	}
+
+	// 先解析请求路径的真实位置，再与每个允许目录比较。
+	abs, err := filepath.Abs(requested)
+	if err != nil {
+		return "", fmt.Errorf("resolve markdown directory: %w", err)
+	}
+	real, err := filepath.EvalSymlinks(abs)
+	if err != nil {
+		return "", fmt.Errorf("resolve markdown directory: %w", err)
+	}
+
+	for _, root := range s.markdownAllowedRoots {
+		root = strings.TrimSpace(root)
+		if root == "" {
+			continue
+		}
+		rootAbs, err := filepath.Abs(root)
+		if err != nil {
+			continue
+		}
+		rootReal, err := filepath.EvalSymlinks(rootAbs)
+		if err != nil {
+			continue
+		}
+
+		// "." 表示允许目录自身；其子目录也可同步。
+		rel, err := filepath.Rel(rootReal, real)
+		if err != nil || !filepath.IsLocal(rel) {
+			continue
+		}
+		info, err := os.Stat(real)
+		if err != nil {
+			return "", fmt.Errorf("stat markdown directory: %w", err)
+		}
+		if !info.IsDir() {
+			return "", fmt.Errorf("%w: expected a markdown directory", ErrInvalidArgument)
+		}
+		return real, nil
+	}
+	return "", fmt.Errorf("%w: markdown directory is not allowed", ErrInvalidArgument)
+}
+
+func (s *Service) SyncMarkdownFolderAllowed(ctx context.Context, kbID, rootPath string) (*SyncResult, error) {
+	resolved, err := s.allowedMarkdownRoot(rootPath)
+	if err != nil {
+		return nil, err
+	}
+	// 后续枚举文件时统一使用经过校验的真实目录。
+	return s.SyncMarkdownFolder(ctx, kbID, resolved)
+}
```
