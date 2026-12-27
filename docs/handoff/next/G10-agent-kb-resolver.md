# 让 Agent 服务能查询知识库的空间归属

在 kb/service.go 替换 EnsureKBWorkspace 并增加 KBExists；在 agent/service.go 增加接口、字段和配置方法；在 cmd/server/main.go 创建 kbService 后注入。

参数顺序不同。只装配版本配置校验所需依赖，下一步将经校验的 kb_ids 写入版本快照。

```diff
--- a/internal/platform/kb/service.go
+++ b/internal/platform/kb/service.go
@@ -138,23 +138,31 @@
 }

 func (s *Service) EnsureKBWorkspace(ctx context.Context, kbID, workspaceID string) error {
+	ok, err := s.KBExists(ctx, workspaceID, kbID)
+	if err != nil {
+		return err
+	}
+	if !ok {
+		return ErrKBNotFound
+	}
+	return nil
+}
+
+// KBExists 供 Agent 配置版本时检查知识库归属。
+func (s *Service) KBExists(ctx context.Context, workspaceID, kbID string) (bool, error) {
     if strings.TrimSpace(workspaceID) == "" {
-		return fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
+		return false, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
     }
     if err := uuid.Validate(kbID); err != nil {
-		return fmt.Errorf("%w: invalid kb id", ErrInvalidArgument)
-	}
-
+		return false, fmt.Errorf("%w: invalid kb id", ErrInvalidArgument)
+	}
+
+	// 保留查询错误；查到记录后再比较它实际所属的空间。
     base, err := s.store.GetKB(ctx, kbID)
     if err != nil {
-		return fmt.Errorf("get kb: %w", err)
-	}
-
-	// 对当前空间而言，另一个空间的知识库也不可见。
-	if base.WorkspaceID != workspaceID {
-		return ErrKBNotFound
-	}
-	return nil
+		return false, fmt.Errorf("get kb: %w", err)
+	}
+	return base.WorkspaceID == workspaceID, nil
 }

 func (s *Service) ListConnectors(ctx context.Context, kbID string) ([]*domain.ConnectorInstance, error) {
--- a/internal/platform/agent/service.go
+++ b/internal/platform/agent/service.go
@@ -26,6 +26,10 @@

 type ToolVersionResolver interface {
     ResolvePublishedToolVersionID(ctx context.Context, workspaceID, toolID string) (string, error)
+}
+
+type KBResolver interface {
+	KBExists(ctx context.Context, workspaceID, kbID string) (bool, error)
 }

 type Store interface {
@@ -46,6 +50,7 @@
     prompts PromptVersionChecker
     models  ModelProfileVersionChecker
     tools   ToolVersionResolver
+	kbs     KBResolver
 }

 func NewService(store Store, prompts PromptVersionChecker, models ModelProfileVersionChecker) *Service {
@@ -316,6 +321,10 @@
     s.tools = tools
 }

+func (s *Service) ConfigureKBResolver(kbs KBResolver) {
+	s.kbs = kbs
+}
+
 func (s *Service) resolveSnapshotTools(
     ctx context.Context, workspaceID string, requested []string,
 ) ([]string, []string, error) {
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -146,6 +146,7 @@
     defer queueClient.Close()
     kbService := kb.NewService(kbStore, kbIndex, queueClient)
     kbService.ConfigureMarkdownAllowedRoots(cfg.KBMarkdownAllowedRoots)
+	agentService.ConfigureKBResolver(kbService)

     handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
         Agent:        agentService,
```
