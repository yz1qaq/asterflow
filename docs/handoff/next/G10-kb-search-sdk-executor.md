# 把知识库混合检索包装为 SDK 工具执行器

在 import 增加 encoding/json，在 start 函数结束后追加 newKBSearchExecutor。

外层绑定 kb.Service，内层每次调用时接收参数；先完成执行器，后续接入 Agent 知识库授权及注册。

```diff
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -2,6 +2,7 @@

 import (
     "context"
+	"encoding/json"
     "fmt"
     "log"
     "os"
@@ -172,3 +173,30 @@

     return run(ctx, handler, cfg.HTTPAddr)
 }
+
+// newKBSearchExecutor 把已有的混合检索包装成内置工具的执行函数。
+func newKBSearchExecutor(service *kb.Service) tooling.ExecutorFunc {
+	return func(ctx context.Context, args json.RawMessage) (string, error) {
+		var in struct {
+			KBID  string `json:"kb_id"`
+			Query string `json:"query"`
+			TopK  int    `json:"top_k"`
+		}
+		if err := json.Unmarshal(args, &in); err != nil {
+			return "", fmt.Errorf("decode KB search arguments: %w", err)
+		}
+
+		// SearchMode 统一处理 top_k 的默认值，Agent 工具固定使用混合检索。
+		passages, err := service.SearchMode(ctx, in.KBID, in.Query, in.TopK, retriever.ModeHybrid)
+		if err != nil {
+			return "", err
+		}
+
+		// Executor 返回字符串，把片段连同文档 ID、分块 ID 和得分交回调用方。
+		out, err := json.Marshal(passages)
+		if err != nil {
+			return "", err
+		}
+		return string(out), nil
+	}
+}
```
