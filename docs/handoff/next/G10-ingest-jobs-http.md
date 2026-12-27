# 查询摄取任务 HTTP 入口

在 ListDocuments 方法后追加 Handler。在 internal/api/router.go 的 documents 路由后注册 GET jobs。 候选在临时覆盖层通过编译与 Handler 空列表、两条记录及跨空间测试。待学员保存后接入 React。

```go
func (h *KBHandler) ListIngestJobs(c *gin.Context) {
	kbID := c.Param("kb_id")

	// 任务可能包含文档 ID 和处理错误，先确认知识库属于当前空间。
	if !h.ensureKBWorkspace(c, kbID) {
		return
	}

	jobs, err := h.service.ListIngestJobs(c.Request.Context(), kbID)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, jobs)
}

// internal/api/router.go，紧接 documents 路由
workspaceRoutes.GET("/kbs/:kb_id/jobs", kbHandler.ListIngestJobs)
```
