package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/runtime/skillrunner"
)

type VersionedToolBuilder interface {
	BuildByVersion(ctx context.Context, workspaceID, versionID string) (einotool.InvokableTool, domain.ToolIdentity, error)
}

// ConfigureTools 在启动装配时设置按版本构建工具的依赖。
func (e *Executor) ConfigureTools(builder VersionedToolBuilder) {
	e.toolBuilder = builder
}

func (e *Executor) buildTools(
	ctx context.Context, in RunInput,
) ([]einotool.BaseTool, map[string]domain.ToolIdentity, error) {
	if len(in.ToolVersionIDs) == 0 {
		return nil, nil, nil
	}
	if e.toolBuilder == nil {
		return nil, nil, fmt.Errorf("tool builder is not configured")
	}

	tools := make([]einotool.BaseTool, 0, len(in.ToolVersionIDs))
	identities := make(map[string]domain.ToolIdentity, len(in.ToolVersionIDs))

	for _, versionID := range in.ToolVersionIDs {
		built, identity, err := e.toolBuilder.BuildByVersion(ctx, in.WorkspaceID, versionID)
		if err != nil {
			return nil, nil, fmt.Errorf("build tool version %s: %w", versionID, err)
		}
		info, err := built.Info(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("read tool info for version %s: %w", versionID, err)
		}
		if identity.KBScoped {
			built, err = scopeKnowledgeBaseTool(built, info, in.KBIDs)
			if err != nil {
				return nil, nil, fmt.Errorf("scope knowledge base tool %s: %w", info.Name, err)
			}
		}
		if _, exists := identities[info.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate tool name %q in agent snapshot", info.Name)
		}

		// 模型按名称请求工具，入库时按该名称查回两个 ID。
		identities[info.Name] = identity
		tools = append(tools, built)
	}
	return tools, identities, nil
}

// kbToolPolicy 只保存本轮已经加载的工具和固定版本允许的知识库。
type kbToolPolicy struct {
	tools        map[string]domain.ToolIdentity
	agentKBs     map[string]bool
	active       *skillrunner.Spec
	allowNetwork bool
}

func newKBToolPolicy(tools map[string]domain.ToolIdentity, kbIDs []string) kbToolPolicy {
	allowed := make(map[string]bool, len(kbIDs))
	for _, id := range kbIDs {
		allowed[id] = true
	}
	return kbToolPolicy{tools: tools, agentKBs: allowed}
}

// 输入工具名称和模型生成的参数，判断当前调用是否符合权限要求。
func (p kbToolPolicy) checkCall(name, arguments string) error {
	active := p.active
	if active != nil && name != "skill" && !slices.Contains(active.AllowedTools, name) {
		return fmt.Errorf("tool %q not allowed by active skill %q", name, active.Name)
	}

	identity := p.tools[name]
	if identity.RequiresNetwork && !p.allowNetwork {
		return fmt.Errorf("tool %q requires network access, but the agent version does not allow it", name)
	}

	//普通工具不需要检查知识库权限
	if !identity.KBScoped {
		return nil
	}
	//从模型生成参数重提取知识库ID
	var input struct {
		KBID string `json:"kb_id"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil || input.KBID == "" {
		return fmt.Errorf("tools %q requires a valid kb_id", name)
	}

	//第一层,检查agent 是否绑定这个知识库
	if !p.agentKBs[input.KBID] {
		return fmt.Errorf("knowledge base %q is not attached to the agent", input.KBID)
	}

	// 第二层，检查当前激活的技能是否允许访问这个知识库。
	if active != nil &&
		!slices.Contains(active.AllowedKBs, input.KBID) {

		return fmt.Errorf(
			"knowledge base %q is not allowed by active skill %q",
			input.KBID,
			active.Name,
		)
	}

	return nil

}

func (p kbToolPolicy) deniedCalls(calls []schema.ToolCall) map[string]string {
	denied := make(map[string]string)
	for _, call := range calls {
		if err := p.checkCall(call.Function.Name, call.Function.Arguments); err != nil {
			denied[call.ID] = "error: " + err.Error()
		}
	}
	if len(denied) == 0 {
		return denied
	}

	// 同一条助手消息中的调用为一批；有违规项时，其他调用也不执行。
	for _, call := range calls {
		if _, rejected := denied[call.ID]; !rejected {
			denied[call.ID] = "error: tool call batch rejected because another call violated policy"
		}
	}
	return denied
}

// scopedKBTool 复用原工具的 InvokableRun，只替换本轮返回给模型的描述。
type scopedKBTool struct {
	einotool.InvokableTool
	info *schema.ToolInfo
}

func (t *scopedKBTool) Info(context.Context) (*schema.ToolInfo, error) {
	return t.info, nil
}

func scopeKnowledgeBaseTool(built einotool.InvokableTool, info *schema.ToolInfo, kbIDs []string) (einotool.InvokableTool, error) {
	if len(kbIDs) == 0 || info.ParamsOneOf == nil {
		return built, nil
	}
	params, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		return nil, err
	}

	// 复制整份 JSON，保留工具自定义的 definitions、$ref 和数值约束。
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	properties, _ := fields["properties"].(map[string]any)
	kb, _ := properties["kb_id"].(map[string]any)
	if kb == nil {
		return nil, fmt.Errorf("tool schema has no kb_id property")
	}

	// enum 给出本轮的选项；default 是模型提示，执行时仍须显式传 kb_id。
	kb["enum"] = append([]string(nil), kbIDs...)
	kb["default"] = kbIDs[0]
	description, _ := kb["description"].(string)
	kb["description"] = strings.TrimSpace(description + " Allowed knowledge base IDs: " + strings.Join(kbIDs, ", "))

	scoped := *info
	scoped.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Extras: fields})
	return &scopedKBTool{InvokableTool: built, info: &scoped}, nil
}
