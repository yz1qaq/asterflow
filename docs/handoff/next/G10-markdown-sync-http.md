# 通过 Gin 触发 Markdown 目录同步

在 kb.go 末尾追加请求和 Handler，在 router.go 的 connectors 路由后注册 POST，在 sync.go 内将请求目录不存在映射为参数错误。

固定 Final 的路径与 200 SyncResult 保持一致。非法输入使用已有 JSON 错误格式，后台故障沿用 500。该接口不创建 ConnectorInstance；前端在学员保存后联调。

```diff
--- a/internal/api/v1/kb.go
+++ b/internal/api/v1/kb.go
@@ -116,3 +116,29 @@
     }
     c.JSON(http.StatusOK, jobs)
 }
+
+type SyncConnectorRequest struct {
+	RootPath string `json:"root_path"`
+}
+
+func (h *KBHandler) SyncConnector(c *gin.Context) {
+	kbID := c.Param("kb_id")
+	// 先检查知识库归属，跨空间的请求在访问文件系统前结束。
+	if !h.ensureKBWorkspace(c, kbID) {
+		return
+	}
+
+	var req SyncConnectorRequest
+	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
+		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
+		return
+	}
+
+	// 使用带允许目录检查的入口，传递 HTTP 请求的取消信号。
+	result, err := h.service.SyncMarkdownFolderAllowed(c.Request.Context(), kbID, req.RootPath)
+	if err != nil {
+		writeKBError(c, err)
+		return
+	}
+	c.JSON(http.StatusOK, result)
+}
--- a/internal/api/router.go
+++ b/internal/api/router.go
@@ -216,6 +216,7 @@
         workspaceRoutes.POST("/kbs", kbHandler.CreateKB)
         workspaceRoutes.GET("/kbs", kbHandler.ListKBs)
         workspaceRoutes.GET("/kbs/:kb_id/connectors", kbHandler.ListConnectors)
+		workspaceRoutes.POST("/kbs/:kb_id/connectors/markdown/sync", kbHandler.SyncConnector)
         workspaceRoutes.GET("/kbs/:kb_id/documents", kbHandler.ListDocuments)
         workspaceRoutes.GET("/kbs/:kb_id/jobs", kbHandler.ListIngestJobs)
     }
--- a/internal/platform/kb/sync.go
+++ b/internal/platform/kb/sync.go
@@ -6,6 +6,7 @@
     "context"
     "crypto/sha256"
     "encoding/hex"
+	"errors"
     "fmt"
     "io"
     "os"
@@ -152,6 +153,9 @@
         return "", fmt.Errorf("resolve markdown directory: %w", err)
     }
     real, err := filepath.EvalSymlinks(abs)
+	if errors.Is(err, os.ErrNotExist) {
+		return "", fmt.Errorf("%w: markdown directory does not exist", ErrInvalidArgument)
+	}
     if err != nil {
         return "", fmt.Errorf("resolve markdown directory: %w", err)
     }
```
