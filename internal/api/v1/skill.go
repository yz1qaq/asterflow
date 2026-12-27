package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yz1qaq/asterflow/internal/api/middleware"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
)

type SkillHandler struct {
	service *skill.Service
	agents  *agent.Service
}

func NewSkillHandler(service *skill.Service, agents *agent.Service) *SkillHandler {
	return &SkillHandler{service: service, agents: agents}
}

func (h *SkillHandler) CreateSkill(c *gin.Context) {
	var req skill.CreateSkillRequest
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 身份和工作空间由路由中间件校验后写入请求上下文。
	ctx := c.Request.Context()
	req.WorkspaceID = middleware.GetWorkspaceIDFromContext(ctx)
	req.CreatedBy = middleware.GetUserIDFromContext(ctx)

	sk, version, err := h.service.CreateSkill(ctx, req)
	if errors.Is(err, skill.ErrInvalidSkill) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create skill failed"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"skill": sk, "version": version})
}

func (h *SkillHandler) ListSkills(c *gin.Context) {
	ctx := c.Request.Context()
	// Workspace 中间件已验证当前用户能够访问这个空间。
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)

	items, err := h.service.ListSkills(ctx, workspaceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list skills failed"})
		return
	}
	c.JSON(http.StatusOK, items)
}

func (h *SkillHandler) ListVersions(c *gin.Context) {
	ctx := c.Request.Context()
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	items, err := h.service.ListVersions(ctx, c.Param("skill_id"), workspaceID)
	switch {
	case errors.Is(err, skill.ErrSkillNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "skill not found"})
	case errors.Is(err, skill.ErrInvalidSkill):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid skill id"})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list skill versions failed"})
	default:
		c.JSON(http.StatusOK, items)
	}
}

func (h *SkillHandler) CreateVersion(c *gin.Context) {
	var req struct {
		SkillMD string `json:"skill_md"`
	}
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 路径指定技能，中间件提供本次请求的空间和操作者。
	ctx := c.Request.Context()
	skillID := c.Param("skill_id")
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	createdBy := middleware.GetUserIDFromContext(ctx)

	version, err := h.service.CreateVersion(ctx, skillID, workspaceID, req.SkillMD, createdBy)
	switch {
	case errors.Is(err, skill.ErrSkillNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "skill not found"})
	case errors.Is(err, skill.ErrInvalidSkill):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create skill version failed"})
	default:
		// Service 已经写入并返回新版本，可直接响应给前端。
		c.JSON(http.StatusCreated, version)
	}
}

func (h *SkillHandler) Publish(c *gin.Context) {
	var req struct {
		VersionID string `json:"version_id"`
	}

	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	ctx := c.Request.Context()
	skillID := c.Param("skill_id")
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)

	// 发布允许选中草稿，但技能、版本和当前空间必须匹配。
	err := h.service.ValidateVersion(
		ctx, skillID, req.VersionID, workspaceID, false,
	)

	if err == nil {
		// 归属检查通过后，校验已保存的内容和引用，再更新状态。
		err = h.service.Publish(ctx, req.VersionID)
	}

	switch {
	case errors.Is(err, skill.ErrSkillNotFound):
		c.JSON(http.StatusNotFound, gin.H{
			"error": "skill version not found",
		})

	case errors.Is(err, skill.ErrInvalidSkill):
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})

	case errors.Is(err, kb.ErrKBNotFound),
		errors.Is(err, kb.ErrInvalidArgument):
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "allowed-kbs 引用了不可用的知识库",
		})

	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "publish skill failed",
		})

	default:
		c.JSON(http.StatusOK, gin.H{
			"status": "published",
		})
	}
}

func (h *SkillHandler) Subscribe(c *gin.Context) {
	var req struct {
		VersionID string `json:"version_id"`
		AgentID   string `json:"agent_id"`
	}

	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	if h.agents == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "agent server is not configured",
		})
		return
	}

	ctx := c.Request.Context()
	skillID := c.Param("skill_id")
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	userID := middleware.GetUserIDFromContext(ctx)

	err := h.service.ValidateVersion(ctx, skillID, req.VersionID, workspaceID, true)
	switch {
	case errors.Is(err, skill.ErrSkillNotFound):
		c.JSON(http.StatusNotFound, gin.H{
			"error": "skill version not found",
		})
		return
	case errors.Is(err, skill.ErrInvalidSkill):
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "validate skill version failed",
		})
		return
	}

	//把技能追加到agent的dev版本
	version, err := h.agents.AttachSkillVersion(ctx, workspaceID, req.AgentID, req.VersionID, userID)
	if errors.Is(err, agent.ErrAgentDevChanged) {
		c.JSON(http.StatusConflict, gin.H{
			"code":  "agent_dev_changed",
			"error": "agent dev version changed, refresh and retry",
		})
		return
	}

	if err != nil {
		writeAgentError(c, err)
		return
	}

	if err := h.service.Subscribe(ctx, skillID, req.VersionID, version.AgentID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":             "skill_subscription_save_failed",
			"error":            "skill attached but subscription could not be saved",
			"agent_version_id": version.ID,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":        "subscribed",
		"agent_version": version,
	})

}
