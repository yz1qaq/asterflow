# 启动时给知识库注入允许目录

按 diff 修改 Config、Load 和服务端 start，更新 .env.example 配置样例。测试零值断言已由助手更新。

与固定 Final 一致，未设置或空字符串回退 projects，按逗号拆分并忽略空项。相对目录按服务进程的工作目录解析。

```diff
--- a/internal/config/config.go
+++ b/internal/config/config.go
@@ -22,6 +22,7 @@
     AutoseedAdminPassword string
     CredentialSecretKey   string
     ToolAllowedHosts      string
+	KBMarkdownAllowedRoots []string

     SandboxRunnerURL     string
     SandboxRunnerToken   string
@@ -129,6 +130,12 @@
         }
     }

+	// 与 Final 一致：未设置或值为空字符串时，默认允许 projects。
+	rawRoots := os.Getenv("ASTERFLOW_KB_MARKDOWN_ALLOWED_ROOTS")
+	if rawRoots == "" {
+		rawRoots = "projects"
+	}
+
     return Config{
         HTTPAddr:              addr,
         DatabaseURL:           databaseURL,
@@ -139,8 +146,20 @@
         AutoseedAdminPassword: adminPassword,
         RedisURL:              redisURL,
         ToolAllowedHosts:      os.Getenv("ASTERFLOW_TOOL_ALLOWED_HOSTS"),
+		KBMarkdownAllowedRoots: splitList(rawRoots),
         SandboxRunnerURL:      runnerURL,
         SandboxRunnerToken:    runnerToken,
         SandboxRunnerTimeout:  executionTimeout + runnerGrace,
     }, nil
 }
+
+// splitList 将逗号分隔的配置拆成列表，忽略空项并保留顺序。
+func splitList(value string) []string {
+	var items []string
+	for _, part := range strings.Split(value, ",") {
+		if item := strings.TrimSpace(part); item != "" {
+			items = append(items, item)
+		}
+	}
+	return items
+}
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -144,6 +144,7 @@
     queueClient := jobs.NewClient(redisClient)
     defer queueClient.Close()
     kbService := kb.NewService(kbStore, kbIndex, queueClient)
+	kbService.ConfigureMarkdownAllowedRoots(cfg.KBMarkdownAllowedRoots)

     handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
         Agent:        agentService,
--- a/.env.example
+++ b/.env.example
@@ -25,6 +25,9 @@
 # 可选，用逗号分隔允许访问的内部工具主机。
 ASTERFLOW_TOOL_ALLOWED_HOSTS=

+# Markdown 同步允许的根目录，多个目录用逗号分隔。
+ASTERFLOW_KB_MARKDOWN_ALLOWED_ROOTS=projects
+
 # 平台访问 Runner 的地址；两个服务使用同一枚至少 32 字节的独立令牌。
 ASTERFLOW_SANDBOX_RUNNER_URL=http://127.0.0.1:8081
 ASTERFLOW_SANDBOX_RUNNER_TOKEN=
```
