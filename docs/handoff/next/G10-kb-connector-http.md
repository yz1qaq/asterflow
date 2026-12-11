# G10 知识库来源列表 HTTP

学员按差异手写，已有 Service 和 Store 已保存。临时 Gin 路由与独立 PostgreSQL 验证同空间返回空数组和已绑定来源、跨空间与不存在返回相同 404、无 Token 401、无效 UUID 400。未写入正式路由，待学员保存，随后接桌面来源列表。

```diff
--- internal/api/v1/kb.go
+++ internal/api/v1/kb.go
@@ -46,8 +46,37 @@
     c.JSON(http.StatusOK, bases)
 }

+func (h *KBHandler) ListConnectors(c *gin.Context) {
+	kbID := c.Param("kb_id")
+	if !h.ensureKBWorkspace(c, kbID) {
+		return
+	}
+
+	// 归属检查通过后，才读取这个知识库的来源配置。
+	items, err := h.service.ListConnectors(c.Request.Context(), kbID)
+	if err != nil {
+		writeKBError(c, err)
+		return
+	}
+	c.JSON(http.StatusOK, items)
+}
+
+func (h *KBHandler) ensureKBWorkspace(c *gin.Context, kbID string) bool {
+	ctx := c.Request.Context()
+	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
+	if err := h.service.EnsureKBWorkspace(ctx, kbID, workspaceID); err != nil {
+		writeKBError(c, err)
+		return false
+	}
+	return true
+}
+
 func writeKBError(c *gin.Context, err error) {
     // 参数错误可以告诉调用方具体原因，存储错误只返回通用提示。
+	if errors.Is(err, kb.ErrKBNotFound) {
+		c.JSON(http.StatusNotFound, gin.H{"error": "knowledge base not found"})
+		return
+	}
     if errors.Is(err, kb.ErrInvalidArgument) {
         c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
         return
--- internal/api/router.go
+++ internal/api/router.go
@@ -215,6 +215,7 @@
         kbHandler := v1.NewKBHandler(services.KB)
         workspaceRoutes.POST("/kbs", kbHandler.CreateKB)
         workspaceRoutes.GET("/kbs", kbHandler.ListKBs)
+		workspaceRoutes.GET("/kbs/:kb_id/connectors", kbHandler.ListConnectors)
     }

     if services.Tool != nil {
```
