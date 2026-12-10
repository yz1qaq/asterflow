// Package api 提供HTTP路由器
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-chi/cors"
	"github.com/yz1qaq/asterflow/study"
	"io/fs"
	"strings"

	"github.com/yz1qaq/asterflow/internal/api/middleware"
	"github.com/yz1qaq/asterflow/internal/api/streaming"
	v1 "github.com/yz1qaq/asterflow/internal/api/v1"
	"github.com/yz1qaq/asterflow/internal/infrastructure/jobs"
	"github.com/yz1qaq/asterflow/internal/infrastructure/metrics"
	"github.com/yz1qaq/asterflow/internal/platform"
	"github.com/yz1qaq/asterflow/internal/runtime/cache"
	"github.com/yz1qaq/asterflow/internal/runtime/engine"
)

type LarkConfig struct {
	VerifyToken     string
	EncryptKey      string
	AgentID         string
	OutboundEnabled bool
}

// Handler HTTP处理器
type Handler struct {
	platform       *platform.Service
	runtime        *engine.Engine
	jobs           *jobs.Client
	webhookSecret  string
	lark           LarkConfig
	exporter       v1.ObjectExporter
	observability  ObservabilityConfig
	readiness      []ReadinessCheck
	allowedOrigins []string
	idemStore      cache.IdemStore
}

// SetAllowedOrigins 配置 HTTP CORS 与 WebSocket 共用的来源白名单。
func (h *Handler) SetAllowedOrigins(origins []string) *Handler {
	h.allowedOrigins = append([]string(nil), origins...)
	return h
}

// SetLark 注入飞书事件验证、默认 Agent 与自动回复客户端。
func (h *Handler) SetLark(cfg LarkConfig) *Handler {
	h.lark = cfg
	return h
}

type ObservabilityConfig struct {
	OTLPEndpoint      string
	LangfuseUIURL     string
	LangfuseProjectID string
}

// ReadinessCheck 描述一个影响服务接流量能力的依赖检查。
type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

// NewHandler 创建HTTP处理器
func NewHandler(platform *platform.Service, runtime *engine.Engine, jobs *jobs.Client, webhookSecret string, exporter v1.ObjectExporter) *Handler {
	return &Handler{
		platform:       platform,
		runtime:        runtime,
		jobs:           jobs,
		webhookSecret:  webhookSecret,
		exporter:       exporter,
		allowedOrigins: []string{"http://localhost:8080", "http://localhost:5173"},
		idemStore:      cache.NewMemoryIdemStore(),
	}
}

// SetIdempotencyStore 注入跨进程幂等与入站事件去重存储。
func (h *Handler) SetIdempotencyStore(store cache.IdemStore) *Handler {
	if store != nil {
		h.idemStore = store
	}
	return h
}

// SetObservability 注入可观测端点配置(OTLP/Langfuse),供 GET /api/v1/observability 暴露给 Admin 页。
func (h *Handler) SetObservability(cfg ObservabilityConfig) *Handler {
	h.observability = cfg
	return h
}

// SetReadiness 注入数据库、缓存等就绪检查。
func (h *Handler) SetReadiness(checks ...ReadinessCheck) *Handler {
	h.readiness = checks
	return h
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	for _, check := range h.readiness {
		if check.Check == nil {
			continue
		}
		if err := check.Check(ctx); err != nil {
			http.Error(w, fmt.Sprintf("not ready: %s", check.Name), http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// endpoint carries Gin route parameters into standard net/http handlers.
// The runtime, HTTP middleware, streaming and worker share context.Context.
func endpoint(handler http.HandlerFunc, middleware ...func(http.Handler) http.Handler) gin.HandlerFunc {
	var wrapped http.Handler = handler
	for i := len(middleware) - 1; i >= 0; i-- {
		wrapped = middleware[i](wrapped)
	}
	return func(c *gin.Context) {
		for _, param := range c.Params {
			c.Request.SetPathValue(param.Key, param.Value)
		}
		wrapped.ServeHTTP(c.Writer, c.Request)
	}
}

func (h *Handler) Routes() http.Handler {
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.RedirectTrailingSlash = false
	auth := middleware.Auth(h.platform.IAM)
	workspace := middleware.Workspace(h.platform.IAM)
	idem := middleware.Idempotency(h.idemStore)
	protected := func(fn http.HandlerFunc) gin.HandlerFunc { return endpoint(fn, auth, workspace, idem) }
	admin := func(fn http.HandlerFunc) gin.HandlerFunc {
		return endpoint(fn, auth, workspace, idem, middleware.RequireGlobalAdmin())
	}
	stream := func(fn http.HandlerFunc) gin.HandlerFunc { return endpoint(fn, auth, workspace) }

	// /health 保留历史路径；/healthz 仅检查进程存活；/readyz 检查外部依赖。
	healthOK := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}
	r.GET("/health", endpoint(healthOK))
	r.GET("/healthz", endpoint(healthOK))
	r.GET("/readyz", endpoint(h.ready))

	// Prometheus 指标。
	r.GET("/metrics", gin.WrapH(metrics.Handler()))

	// Webhook 使用独立签名校验，无需 JWT。
	integrationHandler := v1.NewIntegrationHandler(h.webhookSecret, h.runtime).
		WithLark(h.lark.VerifyToken, h.lark.EncryptKey, h.lark.AgentID, h.lark.OutboundEnabled).
		WithLarkQueue(h.jobs).
		WithReplayStore(h.idemStore)
	r.POST("/integrations/webhook", endpoint(integrationHandler.Webhook))
	r.POST("/integrations/lark/events", endpoint(integrationHandler.LarkEvents))

	// API v1路由
	v1Routes := r.Group("/api/v1")
	// 认证路由（无需认证）
	authHandler := v1.NewAuthHandler(h.platform.IAM)
	v1Routes.POST("/auth/login", endpoint(authHandler.Login))

	// 需要认证的路由
	// IAM：用户与工作空间。
	v1Routes.POST("/auth/register", admin(authHandler.CreateUser))
	iamHandler := v1.NewIAMHandler(h.platform.IAM)
	v1Routes.GET("/users", admin(iamHandler.ListUsers))
	v1Routes.GET("/workspaces", protected(iamHandler.ListWorkspaces))
	v1Routes.POST("/workspaces", protected(iamHandler.CreateWorkspace))
	v1Routes.GET("/workspaces/:workspace_id/members", protected(iamHandler.ListWorkspaceMembers))
	v1Routes.PUT("/workspaces/:workspace_id/members/:user_id", protected(iamHandler.UpsertWorkspaceMember))
	v1Routes.DELETE("/workspaces/:workspace_id/members/:user_id", protected(iamHandler.DeleteWorkspaceMember))

	// Agent路由
	agentHandler := v1.NewAgentHandler(h.platform.Agent, h.runtime, h.platform.Approvals)
	v1Routes.POST("/agents", protected(agentHandler.CreateAgent))
	v1Routes.GET("/agents", protected(agentHandler.ListAgents))
	v1Routes.GET("/agents/:agent_id", protected(agentHandler.GetAgent))
	v1Routes.GET("/agents/:agent_id/versions", protected(agentHandler.ListAgentVersions))
	v1Routes.GET("/agents/:agent_id/input-schema", protected(agentHandler.GetUserPromptInputSpec))
	v1Routes.POST("/agents/:agent_id/versions", protected(agentHandler.CreateAgentVersion))
	v1Routes.POST("/agents/:agent_id/promote", protected(agentHandler.PromoteAgentVersion))
	v1Routes.POST("/agents/:agent_id/chat", protected(agentHandler.Chat))
	v1Routes.GET("/conversations", protected(agentHandler.ListConversations))
	v1Routes.GET("/conversations/:conversation_id", protected(agentHandler.GetConversation))

	// Tool Registry。
	toolHandler := v1.NewToolHandler(h.platform.Tool, h.platform.Registry)
	v1Routes.POST("/tools", protected(toolHandler.CreateTool))
	v1Routes.GET("/tools", protected(toolHandler.ListTools))
	v1Routes.GET("/tools/:tool_id/versions", protected(toolHandler.ListToolVersions))
	v1Routes.POST("/tools/:tool_id/versions", protected(toolHandler.CreateToolVersion))
	v1Routes.POST("/tools/:tool_id/test", protected(toolHandler.TestTool))
	v1Routes.POST("/tools/:tool_id/publish", protected(toolHandler.PublishTool))
	v1Routes.POST("/tools/:tool_id/versions/:version_id/publish", protected(toolHandler.PublishToolVersion))

	// Knowledge Base。
	kbHandler := v1.NewKBHandler(h.platform.KB)
	v1Routes.POST("/kbs", protected(kbHandler.CreateKB))
	v1Routes.GET("/kbs", protected(kbHandler.ListKBs))
	v1Routes.POST("/kbs/:kb_id/connectors/markdown/sync", protected(kbHandler.SyncConnector))
	v1Routes.GET("/kbs/:kb_id/connectors", protected(kbHandler.ListConnectors))
	v1Routes.GET("/kbs/:kb_id/documents", protected(kbHandler.ListDocuments))
	v1Routes.POST("/kbs/:kb_id/search", protected(kbHandler.Search))
	v1Routes.GET("/kbs/:kb_id/jobs", protected(kbHandler.ListIngestJobs))

	// Prompt 中心。
	promptHandler := v1.NewPromptHandler(h.platform.Prompt)
	v1Routes.POST("/prompts", protected(promptHandler.CreatePrompt))
	v1Routes.GET("/prompts", protected(promptHandler.ListPrompts))
	v1Routes.POST("/prompts/:prompt_id/versions", protected(promptHandler.CreateVersion))
	v1Routes.GET("/prompts/:prompt_id/versions", protected(promptHandler.ListVersions))
	v1Routes.POST("/prompts/:prompt_id/promote", protected(promptHandler.Promote))
	v1Routes.POST("/prompts/:prompt_id/rollback", protected(promptHandler.Rollback))
	v1Routes.GET("/prompts/:prompt_id/diff", protected(promptHandler.Diff))
	v1Routes.POST("/prompts/:prompt_id/render", protected(promptHandler.Render))
	v1Routes.POST("/prompts/:prompt_id/experiments", protected(promptHandler.StartExperiment))
	v1Routes.POST("/prompts/:prompt_id/rollouts", protected(promptHandler.StartRollout))
	v1Routes.PUT("/prompts/:prompt_id/rollouts/traffic", protected(promptHandler.UpdateRolloutTraffic))
	v1Routes.POST("/prompts/:prompt_id/rollouts/complete", protected(promptHandler.CompleteRollout))
	v1Routes.POST("/prompts/:prompt_id/rollouts/rollback", protected(promptHandler.RollbackRollout))

	// 模型账号 / 部署 / Profile 控制面。
	modelHandler := v1.NewModelConfigHandler(h.platform.ModelConfig)
	v1Routes.POST("/model-accounts", protected(modelHandler.CreateProviderAccount))
	v1Routes.GET("/model-accounts", protected(modelHandler.ListProviderAccounts))
	v1Routes.PUT("/model-accounts/:account_id/api-key", protected(modelHandler.RotateProviderAPIKey))
	v1Routes.POST("/model-deployments", protected(modelHandler.CreateDeployment))
	v1Routes.GET("/model-deployments", protected(modelHandler.ListDeployments))
	v1Routes.PUT("/model-deployments/:deployment_id/pricing", protected(modelHandler.UpdateDeploymentPricing))
	v1Routes.POST("/model-profiles", protected(modelHandler.CreateProfile))
	v1Routes.GET("/model-profiles", protected(modelHandler.ListProfiles))
	v1Routes.GET("/model-profile-versions", protected(modelHandler.ListWorkspaceProfileVersions))
	v1Routes.POST("/model-profiles/:profile_id/versions", protected(modelHandler.CreateProfileVersion))
	v1Routes.GET("/model-profiles/:profile_id/versions", protected(modelHandler.ListProfileVersions))
	v1Routes.PUT("/model-bindings", protected(modelHandler.BindProject))
	v1Routes.GET("/model-bindings", protected(modelHandler.GetProjectBinding))

	// Skills。
	skillHandler := v1.NewSkillHandler(h.platform.Skill, h.platform.Agent)
	v1Routes.POST("/skills", protected(skillHandler.CreateSkill))
	v1Routes.GET("/skills", protected(skillHandler.ListSkills))
	v1Routes.GET("/skills/:skill_id/versions", protected(skillHandler.ListVersions))
	v1Routes.POST("/skills/:skill_id/versions", protected(skillHandler.CreateVersion))
	v1Routes.POST("/skills/:skill_id/publish", protected(skillHandler.Publish))
	v1Routes.POST("/skills/:skill_id/subscribe", protected(skillHandler.Subscribe))

	// Eval 门禁。
	evalHandler := v1.NewEvalHandler(h.platform.Eval, h.runtime, h.platform.Agent)
	v1Routes.POST("/eval/datasets", protected(evalHandler.CreateDataset))
	v1Routes.GET("/eval/datasets", protected(evalHandler.ListDatasets))
	v1Routes.POST("/eval/datasets/:dataset_id/cases", protected(evalHandler.AddCase))
	v1Routes.GET("/eval/datasets/:dataset_id/cases", protected(evalHandler.ListCases))
	v1Routes.GET("/eval/datasets/:dataset_id/runs", protected(evalHandler.ListRuns))
	v1Routes.POST("/eval/runs", protected(evalHandler.Run))

	// Audit 与 Guard。
	auditHandler := v1.NewAuditHandler(h.platform.Audit, h.exporter)
	v1Routes.GET("/audit/logs", protected(auditHandler.Logs))
	v1Routes.POST("/audit/exports", protected(auditHandler.Export))
	v1Routes.GET("/guard/injection-logs", protected(auditHandler.InjectionLogs))
	guardHandler := v1.NewGuardHandler(h.platform.GuardConfig)
	v1Routes.GET("/guard/rules", protected(guardHandler.ListRules))
	v1Routes.POST("/guard/rules", protected(guardHandler.CreateRule))
	v1Routes.PUT("/guard/rules/:rule_id", protected(guardHandler.UpdateRule))
	v1Routes.GET("/guard/quotas", protected(guardHandler.ListQuotas))
	v1Routes.PUT("/guard/quotas/:metric", protected(guardHandler.SetQuota))

	// 人在环审批队列。
	approvalHandler := v1.NewApprovalHandler(h.platform.Approvals, h.jobs, h.platform.Audit)
	v1Routes.GET("/approvals", protected(approvalHandler.List))
	v1Routes.POST("/approvals/:approval_id/approve", protected(approvalHandler.Approve))
	v1Routes.POST("/approvals/:approval_id/reject", protected(approvalHandler.Reject))
	v1Routes.POST("/conversations/:conversation_id/a2ui/actions", protected(approvalHandler.A2UIAction))

	// 多 Agent Team 编排。
	teamHandler := v1.NewTeamHandler(h.platform.Team, h.runtime)
	v1Routes.POST("/teams", protected(teamHandler.Create))
	v1Routes.GET("/teams", protected(teamHandler.List))
	v1Routes.GET("/teams/:team_id/versions", protected(teamHandler.ListVersions))
	v1Routes.POST("/teams/:team_id/versions", protected(teamHandler.CreateVersion))
	v1Routes.POST("/teams/:team_id/promote", protected(teamHandler.PromoteVersion))
	v1Routes.POST("/teams/runs", protected(teamHandler.Run))     // team_id + env 拉快照跑
	v1Routes.POST("/teams/ad-hoc", protected(teamHandler.AdHoc)) // 直接传 mode+members(调试)

	// 用户信息
	v1Routes.GET("/me", protected(func(w http.ResponseWriter, r *http.Request) {
		userID := middleware.GetUserIDFromContext(r.Context())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"user_id":     userID,
			"global_role": middleware.GetGlobalRoleFromContext(r.Context()),
		})
	}))

	// 向 Admin 暴露可观测端点配置。
	v1Routes.GET("/observability", protected(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metrics_url":         "/metrics",
			"healthz_url":         "/healthz",
			"readyz_url":          "/readyz",
			"otlp_endpoint":       h.observability.OTLPEndpoint,
			"traces_enabled":      h.observability.OTLPEndpoint != "",
			"langfuse_ui_url":     h.observability.LangfuseUIURL,
			"langfuse_project_id": h.observability.LangfuseProjectID,
		})
	}))

	streams := r.Group("/stream")
	sseHandler := streaming.NewSSEHandler(h.runtime)
	streams.POST("/agents/:agent_id/chat", stream(sseHandler.ChatStream))
	wsHandler := streaming.NewWSHandler(h.runtime, h.allowedOrigins)
	streams.GET("/agents/:agent_id/ws", stream(wsHandler.ChatWebSocket))
	classroom, err := fs.Sub(study.Files, "site")
	if err != nil {
		panic(err)
	}
	lessons := gin.WrapH(http.StripPrefix("/learn/", http.FileServer(http.FS(classroom))))
	r.GET("/learn", func(c *gin.Context) { c.Redirect(http.StatusTemporaryRedirect, "/learn/") })
	r.GET("/learn/*path", lessons)
	r.HEAD("/learn/*path", lessons)
	assets := spaFileServer(resolveWebRoot())
	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) || strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/stream/") || strings.HasPrefix(path, "/integrations/") {
			http.NotFound(c.Writer, c.Request)
			return
		}
		assets(c.Writer, c.Request)
	})
	withCORS := cors.Handler(cors.Options{
		AllowedOrigins:   h.allowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "Idempotency-Key", "X-CSRF-Token", "X-Workspace-ID"},
		ExposedHeaders:   []string{"Link", "X-Request-ID", "X-Idempotent-Replay"},
		AllowCredentials: false,
		MaxAge:           300,
	})(r)
	return middleware.Recover()(middleware.TraceHTTP()(middleware.RequestID()(middleware.Logger()(withCORS))))
}
