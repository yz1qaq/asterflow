# 在模型可见的工具描述中标出知识库范围

增加 bytes、strings 和 jsonschema 的导入，在 tools.go 追加 scopedKBTool、Info 和 scopeKnowledgeBaseTool，并在 buildTools 获取描述后、记录工具前接入。

沿用 Final 的描述裁剪和执行前校验；保留 AsterFlow 原始 Schema 中的扩展字段，原工具实例负责执行。

```diff
--- a/internal/runtime/engine/tools.go
+++ b/internal/runtime/engine/tools.go
@@ -1,12 +1,15 @@
 package engine

 import (
+	"bytes"
     "context"
     "encoding/json"
     "fmt"
+	"strings"

     einotool "github.com/cloudwego/eino/components/tool"
     "github.com/cloudwego/eino/schema"
+	"github.com/eino-contrib/jsonschema"
     "github.com/yz1qaq/asterflow/internal/domain"
 )

@@ -40,6 +43,12 @@
         info, err := built.Info(ctx)
         if err != nil {
             return nil, nil, fmt.Errorf("read tool info for version %s: %w", versionID, err)
+		}
+		if identity.KBScoped {
+			built, err = scopeKnowledgeBaseTool(built, info, in.KBIDs)
+			if err != nil {
+				return nil, nil, fmt.Errorf("scope knowledge base tool %s: %w", info.Name, err)
+			}
         }
         if _, exists := identities[info.Name]; exists {
             return nil, nil, fmt.Errorf("duplicate tool name %q in agent snapshot", info.Name)
@@ -102,3 +111,50 @@
     }
     return denied
 }
+
+// scopedKBTool 复用原工具的 InvokableRun，只替换本轮返回给模型的描述。
+type scopedKBTool struct {
+	einotool.InvokableTool
+	info *schema.ToolInfo
+}
+
+func (t *scopedKBTool) Info(context.Context) (*schema.ToolInfo, error) {
+	return t.info, nil
+}
+
+func scopeKnowledgeBaseTool(built einotool.InvokableTool, info *schema.ToolInfo, kbIDs []string) (einotool.InvokableTool, error) {
+	if len(kbIDs) == 0 || info.ParamsOneOf == nil {
+		return built, nil
+	}
+	params, err := info.ParamsOneOf.ToJSONSchema()
+	if err != nil {
+		return nil, err
+	}
+
+	// 复制整份 JSON，保留工具自定义的 definitions、$ref 和数值约束。
+	raw, err := json.Marshal(params)
+	if err != nil {
+		return nil, err
+	}
+	var fields map[string]any
+	decoder := json.NewDecoder(bytes.NewReader(raw))
+	decoder.UseNumber()
+	if err := decoder.Decode(&fields); err != nil {
+		return nil, err
+	}
+	properties, _ := fields["properties"].(map[string]any)
+	kb, _ := properties["kb_id"].(map[string]any)
+	if kb == nil {
+		return nil, fmt.Errorf("tool schema has no kb_id property")
+	}
+
+	// enum 给出本轮的选项；default 是模型提示，执行时仍须显式传 kb_id。
+	kb["enum"] = append([]string(nil), kbIDs...)
+	kb["default"] = kbIDs[0]
+	description, _ := kb["description"].(string)
+	kb["description"] = strings.TrimSpace(description + " Allowed knowledge base IDs: " + strings.Join(kbIDs, ", "))
+
+	scoped := *info
+	scoped.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Extras: fields})
+	return &scopedKBTool{InvokableTool: built, info: &scoped}, nil
+}
```
