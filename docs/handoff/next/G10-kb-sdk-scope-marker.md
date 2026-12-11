# 按工具版本配置识别知识库检索工具

在 domain.ToolIdentity 添加 KBScoped；在 tooling/eino.go 的 BuildByVersion 前添加常量和识别函数，在其返回值中填写标记。

参考 Final 的 isKBScopedTool；从实际 SDK 名称识别，沿现有 BuildByVersion 的 ToolIdentity 返回给引擎。此步仅传递标记。

```diff
--- a/internal/domain/tool.go
+++ b/internal/domain/tool.go
@@ -18,6 +18,7 @@
 type ToolIdentity struct {
     ToolID    string
     VersionID string
+	KBScoped  bool `json:"-"` // 执行时需要校验本次会话可访问的知识库。
 }

 type ToolVersion struct {
--- a/internal/runtime/tooling/eino.go
+++ b/internal/runtime/tooling/eino.go
@@ -49,6 +49,17 @@
     return &executorInvokableTool{info: info, executor: built.Executor}, nil
 }

+const KBSearchSDKName = "search_knowledge_base"
+
+func isKBScopedTool(cfg *tool.ToolConfig) bool {
+	// 用版本配置里的 SDK 注册名识别工具，工作空间可以自定义展示名。
+	if cfg == nil || cfg.SourceType != "internal_sdk" {
+		return false
+	}
+	name, _ := cfg.EndpointConfig["sdk_name"].(string)
+	return name == KBSearchSDKName
+}
+
 // BuildByVersion 根据会话快照固定的工具版本构造 Eino 工具。
 func (r *Registry) BuildByVersion(
     ctx context.Context, workspaceID, versionID string,
@@ -70,6 +81,8 @@

     // 两个 ID 与执行器来自同一次版本配置读取。
     return built, domain.ToolIdentity{
-		ToolID: target.Tool.ID, VersionID: target.VersionID,
+		ToolID:    target.Tool.ID,
+		VersionID: target.VersionID,
+		KBScoped:  isKBScopedTool(target.Config),
     }, nil
 }
```
