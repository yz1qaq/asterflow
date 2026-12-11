# 聊天时复核固定版本的知识库，并传给引擎

在 agent.Service 增加 GetRuntimeSnapshot；在 conversation 更新接口与两处调用并移除旧解码函数；在 engine.RunInput 增加 KBIDs。

来源是会话指定版本的快照，使用工作空间重新校验，任一失败整轮停止。后续需要在构建工具和工具执行时使用这份范围。

```diff
--- a/internal/platform/agent/service.go
+++ b/internal/platform/agent/service.go
@@ -325,6 +325,26 @@
     return version, nil
 }

+// GetRuntimeSnapshot 加载会话指定的 Agent 版本，在使用前复核知识库归属。
+func (s *Service) GetRuntimeSnapshot(ctx context.Context, workspaceID, agentID, versionID string) (domain.AgentSnapshot, error) {
+	var snapshot domain.AgentSnapshot
+	version, err := s.GetOwnedVersion(ctx, workspaceID, agentID, versionID)
+	if err != nil {
+		return domain.AgentSnapshot{}, err
+	}
+	if err := json.Unmarshal([]byte(version.SnapshotJSON), &snapshot); err != nil {
+		return domain.AgentSnapshot{}, fmt.Errorf("decode agent snapshot: %w", err)
+	}
+
+	// 复用创建版本时的检查，只向引擎传递当前仍可访问的完整范围。
+	ids, err := s.resolveSnapshotKBs(ctx, workspaceID, snapshot.KBIDs)
+	if err != nil {
+		return domain.AgentSnapshot{}, err
+	}
+	snapshot.KBIDs = ids
+	return snapshot, nil
+}
+
 func (s *Service) ConfigureToolResolver(tools ToolVersionResolver) {
     s.tools = tools
 }
--- a/internal/platform/conversation/service.go
+++ b/internal/platform/conversation/service.go
@@ -15,7 +15,7 @@
 var ErrInvalidArgument = errors.New("invalid conversation argument")

 type AgentVersionChecker interface {
-	GetOwnedVersion(ctx context.Context, workspaceID, agentID, versionID string) (*domain.AgentVersion, error)
+	GetRuntimeSnapshot(ctx context.Context, workspaceID, agentID, versionID string) (domain.AgentSnapshot, error)
 }

 // PromptResolver pins prompt-id references to concrete versions at conversation
@@ -71,15 +71,11 @@
     if s.agentsChecker == nil {
         return nil, fmt.Errorf("agent resolver is not configured")
     }
-	agentVersion, err := s.agentsChecker.GetOwnedVersion(ctx, workspaceID, agentID, versionID)
+	snapshot, err := s.agentsChecker.GetRuntimeSnapshot(ctx, workspaceID, agentID, versionID)
     if err != nil {
         return nil, err
     }

-	var snapshot domain.AgentSnapshot
-	if err := json.Unmarshal([]byte(agentVersion.SnapshotJSON), &snapshot); err != nil {
-		return nil, fmt.Errorf("decode agent snapshot: %w", err)
-	}
     runtime, err := s.resolveRuntimeConfig(ctx, workspaceID, snapshot, req.UserID)
     if err != nil {
         return nil, err
--- a/internal/platform/conversation/chat.go
+++ b/internal/platform/conversation/chat.go
@@ -96,7 +96,13 @@
         )
     }

-	snapshot, err := s.loadAgentSnapshot(turnCtx, conv)
+	if s.agentsChecker == nil {
+		return nil, fmt.Errorf("agent resolver is not configured")
+	}
+	// 会话固定了版本，每一轮都按这个版本重新核对知识库。
+	snapshot, err := s.agentsChecker.GetRuntimeSnapshot(
+		turnCtx, conv.WorkspaceID, conv.AgentID, conv.AgentVersionID,
+	)
     if cause := context.Cause(turnCtx); cause != nil {
         return nil, cause
     }
@@ -116,6 +122,7 @@
     result, err := s.engine.Run(turnCtx, engine.RunInput{
         AgentVersionID:      conv.AgentVersionID,
         ToolVersionIDs:      snapshot.ToolVersionIDs,
+		KBIDs:               snapshot.KBIDs,
         TurnRevision:        revision,
         WorkspaceID:         workspaceID,
         ConversationID:      conv.ID,
@@ -199,24 +206,3 @@

     return assistantMessage, nil
 }
-
-func (s *Service) loadAgentSnapshot(
-	ctx context.Context, conv *domain.Conversation,
-) (domain.AgentSnapshot, error) {
-	var snapshot domain.AgentSnapshot
-	if s.agentsChecker == nil {
-		return snapshot, fmt.Errorf("agent resolver is not configured")
-	}
-
-	// 同时核对工作空间、Agent 和会话保存的 Agent 版本。
-	version, err := s.agentsChecker.GetOwnedVersion(
-		ctx, conv.WorkspaceID, conv.AgentID, conv.AgentVersionID,
-	)
-	if err != nil {
-		return snapshot, err
-	}
-	if err := json.Unmarshal([]byte(version.SnapshotJSON), &snapshot); err != nil {
-		return snapshot, fmt.Errorf("decode agent snapshot: %w", err)
-	}
-	return snapshot, nil
-}
--- a/internal/runtime/engine/executor.go
+++ b/internal/runtime/engine/executor.go
@@ -34,6 +34,7 @@
 type RunInput struct {
     AgentVersionID      string            `json:"-"`
     ToolVersionIDs      []string          `json:"-"`
+	KBIDs               []string          `json:"-"`
     TurnRevision        int64             `json:"-"`
     WorkspaceID         string            `json:"-"`
     ConversationID      string            `json:"-"`
```
