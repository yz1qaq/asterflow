# 通过工作空间路由检索知识库片段

在 kb/service.go 追加 SearchMode，在 v1/kb.go 追加 SearchRequest 和 Search，再在已有知识库同步路由后注册 POST search。无需新增 import。

沿用 Final 的可选 ModeSearcher、路由与 JSON 契约。适配现有 Gin 错误处理，在业务层处理空问题和默认值。

```diff
--- a/internal/platform/kb/service.go
+++ b/internal/platform/kb/service.go
@@ -168,3 +168,23 @@
 func (s *Service) ListIngestJobs(ctx context.Context, kbID string) ([]*domain.KbIngestJob, error) {
     return s.store.ListIngestJobs(ctx, kbID)
 }
+
+// SearchMode 为知识库查询选择检索方式，调用方统一接收 Passage。
+func (s *Service) SearchMode(ctx context.Context, kbID, query string, k int, mode string) ([]retriever.Passage, error) {
+	query = strings.TrimSpace(query)
+	if query == "" {
+		return nil, fmt.Errorf("%w: query is required", ErrInvalidArgument)
+	}
+	if k <= 0 {
+		k = 5
+	}
+	if mode == "" {
+		mode = retriever.ModeHybrid
+	}
+
+	// 按实际实现探测可选接口；基础 Searcher 仍可提供默认检索。
+	if ms, ok := s.retriever.(retriever.ModeSearcher); ok {
+		return ms.SearchMode(ctx, kbID, query, k, mode)
+	}
+	return s.retriever.Search(ctx, kbID, query, k)
+}
--- a/internal/api/v1/kb.go
+++ b/internal/api/v1/kb.go
@@ -148,3 +148,30 @@

     c.JSON(http.StatusOK, result)
 }
+
+type SearchRequest struct {
+	Query string `json:"query"`
+	TopK  int    `json:"top_k"`
+	Mode  string `json:"mode"`
+}
+
+func (h *KBHandler) Search(c *gin.Context) {
+	kbID := c.Param("kb_id")
+	// 在检索正文前，确认 URL 中的知识库属于当前工作空间。
+	if !h.ensureKBWorkspace(c, kbID) {
+		return
+	}
+	var req SearchRequest
+	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
+		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
+		return
+	}
+
+	// 请求取消时，嵌入调用与数据库查询也能收到相同的取消信号。
+	passages, err := h.service.SearchMode(c.Request.Context(), kbID, req.Query, req.TopK, req.Mode)
+	if err != nil {
+		writeKBError(c, err)
+		return
+	}
+	c.JSON(http.StatusOK, passages)
+}
--- a/internal/api/router.go
+++ b/internal/api/router.go
@@ -219,6 +219,7 @@
         workspaceRoutes.GET("/kbs/:kb_id/documents", kbHandler.ListDocuments)
         workspaceRoutes.GET("/kbs/:kb_id/jobs", kbHandler.ListIngestJobs)
         workspaceRoutes.POST("/kbs/:kb_id/connectors/markdown/sync", kbHandler.SyncConnector)
+		workspaceRoutes.POST("/kbs/:kb_id/search", kbHandler.Search)
     }

     if services.Tool != nil {
```
