# 将本空间的知识库 ID 固定到 Agent 版本快照

给 VersionInput 和 AgentSnapshot 加 KBIDs；在 buildSnapshot 序列化前调用 resolveSnapshotKBs；在 Agent Handler 映射不可见错误。

旧快照缺少字段即为空列表。聊天运行时的范围消费在后续接入。

```diff
--- a/internal/domain/agent_snapshot.go
+++ b/internal/domain/agent_snapshot.go
@@ -12,6 +12,7 @@
     GenerationConfig      GenerationConfig `json:"generation_config"`
     ToolIDs               []string         `json:"tool_ids,omitempty"`
     ToolVersionIDs        []string         `json:"tool_version_ids,omitempty"`
+	KBIDs                 []string         `json:"kb_ids,omitempty"`
 }

 type PromptSelection struct {
--- a/internal/platform/agent/service.go
+++ b/internal/platform/agent/service.go
@@ -12,6 +12,7 @@
 )

 var ErrInvalidArgument = errors.New("invalid agent argument")
+var ErrKBNotVisible = errors.New("knowledge base not visible in workspace")

 // PromptVersionChecker verifies a pinned prompt version is visible in the workspace.
 type PromptVersionChecker interface {
@@ -67,6 +68,7 @@
     ModelProfileVersionID string                  `json:"model_profile_version_id"`
     GenerationConfig      domain.GenerationConfig `json:"generation_config"`
     ToolIDs               []string                `json:"tool_ids"`
+	KBIDs                 []string                `json:"kb_ids"`
 }

 type CreateAgentRequest struct {
@@ -134,6 +136,11 @@
         }
     }
     toolIDs, toolVersionIDs, err := s.resolveSnapshotTools(ctx, workspaceID, in.ToolIDs)
+	if err != nil {
+		return "", err
+	}
+
+	kbIDs, err := s.resolveSnapshotKBs(ctx, workspaceID, in.KBIDs)
     if err != nil {
         return "", err
     }
@@ -150,6 +157,7 @@
         GenerationConfig:      in.GenerationConfig,
         ToolIDs:               toolIDs,
         ToolVersionIDs:        toolVersionIDs,
+		KBIDs:                 kbIDs,
     })
     if err != nil {
         return "", fmt.Errorf("marshal agent snapshot: %w", err)
@@ -359,3 +367,37 @@
     }
     return toolIDs, versionIDs, nil
 }
+
+// resolveSnapshotKBs 返回本版本可绑定的知识库 ID，保留首次出现的顺序。
+func (s *Service) resolveSnapshotKBs(ctx context.Context, workspaceID string, requested []string) ([]string, error) {
+	var ids []string
+	seen := make(map[string]bool, len(requested))
+	for _, raw := range requested {
+		value := strings.TrimSpace(raw)
+		if value == "" {
+			continue
+		}
+		id, err := uuid.Parse(value)
+		if err != nil {
+			return nil, fmt.Errorf("%w: kb_ids must contain valid UUIDs", ErrInvalidArgument)
+		}
+		// 用规范化后的 UUID 去重，同一个知识库只查一次。
+		kbID := id.String()
+		if seen[kbID] {
+			continue
+		}
+		if s.kbs == nil {
+			return nil, errors.New("knowledge base resolver is not configured")
+		}
+		ok, err := s.kbs.KBExists(ctx, workspaceID, kbID)
+		if err != nil {
+			return nil, fmt.Errorf("check knowledge base %s: %w", kbID, err)
+		}
+		if !ok {
+			return nil, ErrKBNotVisible
+		}
+		seen[kbID] = true
+		ids = append(ids, kbID)
+	}
+	return ids, nil
+}
--- a/internal/api/v1/agent.go
+++ b/internal/api/v1/agent.go
@@ -7,6 +7,7 @@
     "github.com/gin-gonic/gin"
     "github.com/yz1qaq/asterflow/internal/api/middleware"
     "github.com/yz1qaq/asterflow/internal/platform/agent"
+	"github.com/yz1qaq/asterflow/internal/platform/kb"
     "github.com/yz1qaq/asterflow/internal/platform/modelconfig"
     "github.com/yz1qaq/asterflow/internal/platform/prompt"
     "github.com/yz1qaq/asterflow/internal/platform/tool"
@@ -24,6 +25,8 @@
     switch {
     case errors.Is(err, agent.ErrInvalidArgument), errors.Is(err, tool.ErrNoPublishedToolVersion):
         c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
+	case errors.Is(err, agent.ErrKBNotVisible), errors.Is(err, kb.ErrKBNotFound):
+		c.JSON(http.StatusNotFound, gin.H{"error": "knowledge base not found"})
     case errors.Is(err, prompt.ErrPromptVersionNotFound),
         errors.Is(err, modelconfig.ErrProfileVersionNotFound),
         errors.Is(err, tool.ErrToolNotFound),
```
