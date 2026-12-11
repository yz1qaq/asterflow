package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yz1qaq/asterflow/internal/api/middleware"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
)

type KBHandler struct {
	service *kb.Service
}

func NewKBHandler(service *kb.Service) *KBHandler {
	return &KBHandler{service: service}
}

func (h *KBHandler) CreateKB(c *gin.Context) {
	var req kb.CreateKBRequest
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	// 身份和空间取自中间件已经校验的请求上下文。
	ctx := c.Request.Context()
	req.WorkspaceID = middleware.GetWorkspaceIDFromContext(ctx)
	req.CreatedBy = middleware.GetUserIDFromContext(ctx)
	base, err := h.service.CreateKB(ctx, req)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusCreated, base)
}

func (h *KBHandler) ListKBs(c *gin.Context) {
	ctx := c.Request.Context()
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	bases, err := h.service.ListKBs(ctx, workspaceID)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, bases)
}

func (h *KBHandler) ListConnectors(c *gin.Context) {
	kbID := c.Param("kb_id")
	if !h.ensureKBWorkspace(c, kbID) {
		return
	}

	// 归属检查通过后，才读取这个知识库的来源配置。
	items, err := h.service.ListConnectors(c.Request.Context(), kbID)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, items)
}

func (h *KBHandler) ensureKBWorkspace(c *gin.Context, kbID string) bool {
	ctx := c.Request.Context()
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	if err := h.service.EnsureKBWorkspace(ctx, kbID, workspaceID); err != nil {
		writeKBError(c, err)
		return false
	}
	return true
}

func writeKBError(c *gin.Context, err error) {
	// 参数错误可以告诉调用方具体原因，存储错误只返回通用提示。
	if errors.Is(err, kb.ErrKBNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "knowledge base not found"})
		return
	}

	if errors.Is(err, kb.ErrInvalidArgument) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "knowledge base operation failed"})
}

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

type SyncConnectorRequest struct {
	RootPath string `json:"root_path"`
}

func (h *KBHandler) SyncConnector(c *gin.Context) {
	kbID := c.Param("kb_id")

	// 先检查知识库归属，跨空间请求在访问文件系统前结束。
	if !h.ensureKBWorkspace(c, kbID) {
		return
	}

	var req SyncConnectorRequest
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 走带目录校验的入口，并把 HTTP 请求的取消信号传给同步流程。
	result, err := h.service.SyncMarkdownFolderAllowed(
		c.Request.Context(),
		kbID,
		req.RootPath,
	)
	if err != nil {
		writeKBError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

type SearchRequest struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
	Mode  string `json:"mode"`
}

func (h *KBHandler) Search(c *gin.Context) {
	kbID := c.Param("kb_id")

	// 在检索正文前，确认 URL 中的知识库属于当前工作空间。
	if !h.ensureKBWorkspace(c, kbID) {
		return
	}

	var req SearchRequest
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 将请求的取消信号传给嵌入调用和数据库查询。
	passages, err := h.service.SearchMode(
		c.Request.Context(), kbID, req.Query, req.TopK, req.Mode,
	)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, passages)
}
