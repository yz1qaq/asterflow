# 按会话范围检查知识库调用，并判定整批是否拒绝

在 engine/tools.go 导入 encoding/json、Eino schema，并在 buildTools 后追加 kbToolPolicy、构造方法、checkCall 和 deniedCalls。

对应固定 Final 中 toolPolicyError 与 setBatchPolicy 的知识库部分。下一步在 ADK 收到助手消息后计算拒绝表，执行前读取。

```diff
--- a/internal/runtime/engine/tools.go
+++ b/internal/runtime/engine/tools.go
@@ -2,9 +2,11 @@

 import (
     "context"
+	"encoding/json"
     "fmt"

     einotool "github.com/cloudwego/eino/components/tool"
+	"github.com/cloudwego/eino/schema"
     "github.com/yz1qaq/asterflow/internal/domain"
 )

@@ -49,3 +51,54 @@
     }
     return tools, identities, nil
 }
+
+// kbToolPolicy 只保存本轮已经加载的工具和固定版本允许的知识库。
+type kbToolPolicy struct {
+	tools    map[string]domain.ToolIdentity
+	agentKBs map[string]bool
+}
+
+func newKBToolPolicy(tools map[string]domain.ToolIdentity, kbIDs []string) kbToolPolicy {
+	allowed := make(map[string]bool, len(kbIDs))
+	for _, id := range kbIDs {
+		allowed[id] = true
+	}
+	return kbToolPolicy{tools: tools, agentKBs: allowed}
+}
+
+func (p kbToolPolicy) checkCall(name, arguments string) error {
+	// 通过版本标记识别检索工具，工具对模型展示的名称可以自定义。
+	if !p.tools[name].KBScoped {
+		return nil
+	}
+	var input struct {
+		KBID string `json:"kb_id"`
+	}
+	if err := json.Unmarshal([]byte(arguments), &input); err != nil || input.KBID == "" {
+		return fmt.Errorf("tool %q requires a valid kb_id", name)
+	}
+	if !p.agentKBs[input.KBID] {
+		return fmt.Errorf("knowledge base %q is not attached to the agent", input.KBID)
+	}
+	return nil
+}
+
+func (p kbToolPolicy) deniedCalls(calls []schema.ToolCall) map[string]string {
+	denied := make(map[string]string)
+	for _, call := range calls {
+		if err := p.checkCall(call.Function.Name, call.Function.Arguments); err != nil {
+			denied[call.ID] = "error: " + err.Error()
+		}
+	}
+	if len(denied) == 0 {
+		return denied
+	}
+
+	// 同一条助手消息中的调用为一批；有违规项时，其他调用也不执行。
+	for _, call := range calls {
+		if _, rejected := denied[call.ID]; !rejected {
+			denied[call.ID] = "error: tool call batch rejected because another call violated policy"
+		}
+	}
+	return denied
+}
```
