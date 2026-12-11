# G10 知识库 HTTP 路由和启动装配

Handler 已保存。学员应用以下候选差异；Service 中两条重复名称提示修正为对应字段。使用临时 overlay 与独立 PostgreSQL 验证 IAM 登录后 POST 201、同空间 GET 200 回读创建人和库 ID、另一个空间返回空数组、缺 token 401、缺空间和空名称 400；候选启动包编译通过。正式路由和桌面页面待验收。

```diff
--- internal/api/router.go
+++ internal/api/router.go
@@ -13,4 +13,5 @@
     "github.com/yz1qaq/asterflow/internal/platform/conversation"
     "github.com/yz1qaq/asterflow/internal/platform/iam"
+	"github.com/yz1qaq/asterflow/internal/platform/kb"
     "github.com/yz1qaq/asterflow/internal/platform/modelconfig"
     "github.com/yz1qaq/asterflow/internal/platform/prompt"
@@ -47,4 +48,5 @@

 type Services struct {
+	KB           *kb.Service
     Agent        *agent.Service
     Conversation *conversation.Service
@@ -210,4 +212,9 @@
         services = extra[0]
     }
+	if services.KB != nil {
+		kbHandler := v1.NewKBHandler(services.KB)
+		workspaceRoutes.POST("/kbs", kbHandler.CreateKB)
+		workspaceRoutes.GET("/kbs", kbHandler.ListKBs)
+	}
     if services.Tool != nil {
         toolHandler := v1.NewToolHandler(services.Tool, services.ToolRegistry)
--- cmd/server/main.go
+++ cmd/server/main.go
@@ -15,7 +15,9 @@
     "github.com/yz1qaq/asterflow/internal/config"
     "github.com/yz1qaq/asterflow/internal/infrastructure/postgres"
+	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
     "github.com/yz1qaq/asterflow/internal/platform/agent"
     "github.com/yz1qaq/asterflow/internal/platform/conversation"
     "github.com/yz1qaq/asterflow/internal/platform/iam"
+	"github.com/yz1qaq/asterflow/internal/platform/kb"
     "github.com/yz1qaq/asterflow/internal/platform/modelconfig"
     "github.com/yz1qaq/asterflow/internal/platform/prompt"
@@ -104,4 +106,7 @@
     conversationService := conversation.NewService(conversationStore, agentService, promptService, executor)

+	kbStore := kb.NewPostgresStore(pgstore.New(pool))
+	kbService := kb.NewService(kbStore)
+
     toolStore := tool.NewPostgresStore(pool)
     toolService := tool.NewService(toolStore)
@@ -137,4 +142,5 @@

     handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
+		KB:           kbService,
         Agent:        agentService,
         Conversation: conversationService,
--- internal/platform/kb/service.go
+++ internal/platform/kb/service.go
@@ -44,8 +44,8 @@
     }
     if strings.TrimSpace(req.WorkspaceID) == "" {
-		return nil, fmt.Errorf("%w: knowledge base name is required", ErrInvalidArgument)
+		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
     }
     if strings.TrimSpace(req.CreatedBy) == "" {
-		return nil, fmt.Errorf("%w: knowledge base name is required", ErrInvalidArgument)
+		return nil, fmt.Errorf("%w: creator id is required", ErrInvalidArgument)
     }

```
