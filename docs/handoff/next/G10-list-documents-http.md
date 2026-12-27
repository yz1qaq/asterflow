# 文档列表 HTTP 入口

在 ListConnectors 后追加 Handler。在 internal/api/router.go 的 KB 路由组内，紧接 connectors 路由注册 GET documents。 候选在临时覆盖层通过路由编译和 Handler 空列表、跨空间测试；待学员保存后接入 React。

```go
func (h *KBHandler) ListDocuments(c *gin.Context) {
	kbID := c.Param("kb_id")

	// 先确认知识库属于请求上下文中的工作空间，再查询文档。
	if !h.ensureKBWorkspace(c, kbID) {
		return
	}

	docs, err := h.service.ListDocuments(c.Request.Context(), kbID)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, docs)
}

// internal/api/router.go，在现有 connectors 路由下方添加
workspaceRoutes.GET("/kbs/:kb_id/documents", kbHandler.ListDocuments)
```
