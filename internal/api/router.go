package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yz1qaq/asterflow/internal/api/middleware"
	v1 "github.com/yz1qaq/asterflow/internal/api/v1"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/conversation"
	"github.com/yz1qaq/asterflow/internal/platform/iam"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
	"github.com/yz1qaq/asterflow/internal/platform/modelconfig"
	"github.com/yz1qaq/asterflow/internal/platform/prompt"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

type ReadinessChecker interface {
	Ping(ctx context.Context) error
}

// ReadinessChecks 让多个依赖共用一次就绪请求的时间预算。
type ReadinessChecks []func(context.Context) error

func (checks ReadinessChecks) Ping(ctx context.Context) error {
	if len(checks) == 0 {
		return errors.New("no readiness checks configured")
	}

	for _, check := range checks {
		// 两秒总超时已用完时，直接结束本次检查。
		if err := ctx.Err(); err != nil {
			return err
		}
		if check == nil {
			return errors.New("readiness check is nil")
		}
		if err := check(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

type Services struct {
	Agent        *agent.Service
	Conversation *conversation.Service
	Tool         *tool.Service
	ToolRegistry *tooling.Registry
	KB           *kb.Service
	Skill        *skill.Service
}

func NewRouter(
	checker ReadinessChecker,
	iamService *iam.Service,
	modelService *modelconfig.Service,
	promptService *prompt.Service,
	extra ...Services,
) http.Handler {
	router := gin.New()
	router.Use(gin.Recovery())
	//路径存在但是方法错误,返回405
	router.HandleMethodNotAllowed = true
	//关闭尾斜杠重定向,返回404
	router.RedirectTrailingSlash = false

	router.GET("/healthz", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	router.GET("/readyz", func(c *gin.Context) {
		if checker == nil {
			c.String(http.StatusServiceUnavailable, "not ready")
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(),
			2*time.Second,
		)
		defer cancel()

		if err := checker.Ping(ctx); err != nil || ctx.Err() != nil {
			c.String(http.StatusServiceUnavailable, "not ready")
			return
		}

		c.String(http.StatusOK, "ok")
	})
	iamHandler := v1.NewIAMHandler(iamService)

	v1Routes := router.Group("/api/v1")
	v1Routes.POST("/auth/login", iamHandler.Login)

	protected := v1Routes.Group("")
	protected.Use(middleware.Auth(iamService))

	protected.GET("/me", iamHandler.Me)
	protected.GET("/workspaces", iamHandler.ListWorkspaces)
	protected.POST("/workspaces", iamHandler.CreateWorkspace)
	protected.DELETE("/workspaces/:workspace_id/members/:user_id",
		iamHandler.DeleteWorkspaceMember)

	protected.GET(
		"/workspaces/:workspace_id/members",
		iamHandler.ListWorkspaceMembers,
	)

	protected.PUT(
		"/workspaces/:workspace_id/members/:user_id",
		iamHandler.UpsertWorkspaceMember,
	)
	protected.GET(
		"/context",
		middleware.Workspace(iamService),
		iamHandler.Context,
	)

	modelHandler := v1.NewModelConfigHandler(modelService)

	workspaceRoutes := protected.Group("")
	workspaceRoutes.Use(middleware.Workspace(iamService))

	workspaceRoutes.POST(
		"/model-accounts",
		modelHandler.CreateProviderAccount,
	)
	workspaceRoutes.GET(
		"/model-accounts",
		modelHandler.ListProviderAccounts,
	)
	workspaceRoutes.PUT(
		"/model-accounts/:account_id/api-key",
		modelHandler.RotateProviderAPIKey,
	)

	workspaceRoutes.DELETE("/model-accounts/:account_id", modelHandler.DeleteProviderAccount)
	workspaceRoutes.POST("/model-accounts/:account_id/test", modelHandler.TestProviderAccount)

	workspaceRoutes.POST(
		"/model-deployments",
		modelHandler.CreateDeployment,
	)
	workspaceRoutes.GET(
		"/model-deployments",
		modelHandler.ListDeployments,
	)
	workspaceRoutes.PUT(
		"/model-deployments/:deployment_id/pricing",
		modelHandler.UpdateDeploymentPricing,
	)

	workspaceRoutes.POST(
		"/model-profiles",
		modelHandler.CreateProfile,
	)
	workspaceRoutes.GET(
		"/model-profiles",
		modelHandler.ListProfiles,
	)
	workspaceRoutes.POST(
		"/model-profiles/:profile_id/versions",
		modelHandler.CreateProfileVersion,
	)
	workspaceRoutes.GET(
		"/model-profiles/:profile_id/versions",
		modelHandler.ListProfileVersions,
	)

	workspaceRoutes.GET(
		"/model-profile-versions",
		modelHandler.ListWorkspaceProfileVersions,
	)
	workspaceRoutes.GET(
		"/model-bindings",
		modelHandler.GetProjectBinding,
	)
	workspaceRoutes.PUT(
		"/model-bindings",
		modelHandler.BindProject,
	)

	promptHandler := v1.NewPromptHandler(promptService)

	workspaceRoutes.GET("/prompts", promptHandler.ListPrompts)
	workspaceRoutes.POST("/prompts", promptHandler.CreatePrompt)
	workspaceRoutes.GET("/prompts/:prompt_id/versions", promptHandler.ListVersions)
	workspaceRoutes.POST("/prompts/:prompt_id/versions", promptHandler.CreateVersion)
	workspaceRoutes.DELETE("/prompts/:prompt_id/versions/:version_id", promptHandler.DeleteDraft)
	workspaceRoutes.POST("/prompts/:prompt_id/render", promptHandler.Render)
	workspaceRoutes.POST("/prompts/:prompt_id/promote", promptHandler.Promote)
	workspaceRoutes.POST("/prompts/:prompt_id/rollback", promptHandler.Rollback)

	workspaceRoutes.GET("/prompts/:prompt_id/envs", promptHandler.ListEnvs)
	workspaceRoutes.GET("/prompts/:prompt_id/diff", promptHandler.Diff)

	workspaceRoutes.GET("/prompts/:prompt_id/experiments/active", promptHandler.GetActiveExperiment)
	workspaceRoutes.POST("/prompts/:prompt_id/experiments", promptHandler.StartExperiment)
	workspaceRoutes.POST("/prompts/:prompt_id/rollouts", promptHandler.StartRollout)
	workspaceRoutes.PUT("/prompts/:prompt_id/rollouts/traffic", promptHandler.UpdateRolloutTraffic)
	workspaceRoutes.POST("/prompts/:prompt_id/rollouts/complete", promptHandler.CompleteRollout)
	workspaceRoutes.POST("/prompts/:prompt_id/rollouts/rollback", promptHandler.RollbackRollout)
	workspaceRoutes.GET("/prompts/:prompt_id/experiments/:experiment_id/events", promptHandler.ListRolloutEvents)
	workspaceRoutes.GET("/prompts/:prompt_id/env-events", promptHandler.ListEnvEvents)

	var services Services
	if len(extra) > 0 {
		services = extra[0]
	}
	if services.Skill != nil {
		skillHandler := v1.NewSkillHandler(services.Skill, services.Agent)
		workspaceRoutes.POST("/skills", skillHandler.CreateSkill)
		workspaceRoutes.GET("/skills", skillHandler.ListSkills)
		workspaceRoutes.GET("/skills/:skill_id/versions", skillHandler.ListVersions)
		workspaceRoutes.POST("/skills/:skill_id/versions", skillHandler.CreateVersion)
		workspaceRoutes.POST("/skills/:skill_id/publish", skillHandler.Publish)
		workspaceRoutes.POST("/skills/:skill_id/subscribe", skillHandler.Subscribe)
	}
	if services.KB != nil {
		kbHandler := v1.NewKBHandler(services.KB)
		workspaceRoutes.POST("/kbs", kbHandler.CreateKB)
		workspaceRoutes.GET("/kbs", kbHandler.ListKBs)
		workspaceRoutes.GET("/kbs/:kb_id/connectors", kbHandler.ListConnectors)
		workspaceRoutes.GET("/kbs/:kb_id/documents", kbHandler.ListDocuments)
		workspaceRoutes.GET("/kbs/:kb_id/jobs", kbHandler.ListIngestJobs)
		workspaceRoutes.POST("/kbs/:kb_id/connectors/markdown/sync", kbHandler.SyncConnector)
		workspaceRoutes.POST("/kbs/:kb_id/search", kbHandler.Search)

	}

	if services.Tool != nil {
		toolHandler := v1.NewToolHandler(services.Tool, services.ToolRegistry, services.KB)
		workspaceRoutes.GET("/tools", toolHandler.ListTools)
		workspaceRoutes.GET("/tools/:tool_id/versions", toolHandler.ListToolVersions)
		workspaceRoutes.POST("/tools", toolHandler.CreateTool)
		workspaceRoutes.POST("/tools/:tool_id/versions", toolHandler.CreateToolVersion)
		if services.ToolRegistry != nil {
			workspaceRoutes.POST("/tools/:tool_id/test", toolHandler.TestTool)
		}
		workspaceRoutes.POST("/tools/:tool_id/versions/:version_id/publish", toolHandler.PublishToolVersion)
	}
	if services.Agent != nil {
		agentHandler := v1.NewAgentHandler(services.Agent)
		workspaceRoutes.GET("/agents", agentHandler.ListAgents)
		workspaceRoutes.POST("/agents", agentHandler.CreateAgent)
		workspaceRoutes.GET("/agents/:agent_id", agentHandler.GetAgent)
		workspaceRoutes.DELETE("/agents/:agent_id", agentHandler.Delete)
		workspaceRoutes.GET("/agents/:agent_id/versions", agentHandler.ListVersions)
		workspaceRoutes.POST("/agents/:agent_id/versions", agentHandler.CreateVersion)
		workspaceRoutes.GET("/agents/:agent_id/envs", agentHandler.ListEnvs)
		workspaceRoutes.POST("/agents/:agent_id/promote", agentHandler.Promote)

	}
	if services.Conversation != nil {
		conversationHandler := v1.NewConversationHandler(services.Conversation)
		workspaceRoutes.GET("/conversations", conversationHandler.List)
		workspaceRoutes.POST("/conversations", conversationHandler.Create)
		workspaceRoutes.GET("/conversations/:conversation_id", conversationHandler.Get)
		workspaceRoutes.DELETE("/conversations/:conversation_id", conversationHandler.Delete)

		conversationChatHandler := v1.NewConversationChatHandler(services.Conversation)
		workspaceRoutes.POST("/conversations/:conversation_id/chat", conversationChatHandler.Chat)
	}

	adminRoutes := v1Routes.Group("")
	adminRoutes.Use(
		middleware.Auth(iamService),
		middleware.RequireGlobalAdmin(),
	)
	adminRoutes.POST("/auth/register", iamHandler.CreateUser)
	adminRoutes.GET("/users", iamHandler.ListUsers)

	return router
}
