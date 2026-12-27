package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/yz1qaq/asterflow/internal/runtime/skillrunner"
)

type toolBatchGuard struct {
	*adk.BaseChatModelAgentMiddleware
	policy       kbToolPolicy
	mu           sync.RWMutex
	denied       map[string]string
	skillEnabled bool
	activeSkill  *skillrunner.Spec //这一轮对话已经激活了哪个技能
}

var errSkillTrigger = errors.New("emit skill trigger")

// 只记录本次Run已经通过校验的技能
func (g *toolBatchGuard) activateSkill(spec skillrunner.Spec) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.activeSkill = &spec
}

// 返回当前技能的浅拷贝,权限切片只读
func (g *toolBatchGuard) activateSkillSnapshot() *skillrunner.Spec {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.activeSkill == nil {
		return nil
	}
	cloned := *g.activeSkill
	return &cloned
}

// 在每次请求之前筛选可见工具
func (g *toolBatchGuard) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState,
	_ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	active := g.activateSkillSnapshot()
	// 尚未激活技能，保留 Agent 原有的工具目录。
	if active == nil {
		return ctx, state, nil
	}
	// 将技能允许的工具名称转换为 map，方便快速判断。
	allowed := make(map[string]bool, len(active.AllowedTools))
	for _, name := range active.AllowedTools {
		allowed[name] = true
	}
	// 只从 Agent 已有的工具中筛选。
	filtered := make([]*schema.ToolInfo, 0, len(state.ToolInfos))
	for _, info := range state.ToolInfos {
		if info != nil && allowed[info.Name] {
			filtered = append(filtered, info)
		}
	}

	// 更新即将发送给模型的工具列表。
	state.ToolInfos = filtered

	return ctx, state, nil
}

// currentPolicy 给本次检查使用的策略副本附上当前技能
func (g *toolBatchGuard) currentPolicy() kbToolPolicy {
	policy := g.policy
	policy.active = g.activateSkillSnapshot()
	return policy
}

// AfterModelRewriteState 在执行任何工具之前拿到完整的助手消息，包括流式拼接后的参数。
func (g *toolBatchGuard) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState,
	_ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if len(state.Messages) > 0 {
		last := state.Messages[len(state.Messages)-1]
		if last != nil && last.Role == schema.Assistant {
			denied := g.currentPolicy().deniedCalls(last.ToolCalls)
			g.mu.Lock()
			g.denied = denied
			g.mu.Unlock()
		}
	}
	return ctx, state, nil
}

func (g *toolBatchGuard) denial(id, name, arguments string) string {
	g.mu.RLock()
	reason := g.denied[id]
	g.mu.RUnlock()
	if reason != "" {
		return reason
	}
	//同批前面的调用可能刚激活技能,执行前重新读取
	if err := g.currentPolicy().checkCall(name, arguments); err != nil {
		return "error: " + err.Error()
	}
	return ""
}

func toolEventMiddleware(send func(EventType, any) error, batch *toolBatchGuard) compose.ToolMiddleware {
	return compose.ToolMiddleware{
		Invokable: func(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
			return func(ctx context.Context, input *compose.ToolInput) (*compose.ToolOutput, error) {
				//内置skill有自己的触发事件,不把技能正文当作业务工具结果广播
				if batch.skillEnabled && input.Name == "skill" {
					if reason := batch.denial(input.CallID, input.Name, input.Arguments); reason != "" {
						return &compose.ToolOutput{Result: reason}, nil
					}
					output, err := next(ctx, input)
					if err != nil {
						_, interrupted := compose.IsInterruptRerunError(err)
						if interrupted || ctx.Err() != nil || errors.Is(err, errSkillTrigger) {
							return nil, err
						}
						return &compose.ToolOutput{Result: "error:skill unavailable"}, nil
					}
					return output, nil
				}

				// 先通知客户端，再执行工具。
				if err := send(EventToolCall, ToolCallEvent{
					CallID: input.CallID, Name: input.Name, Arguments: input.Arguments,
				}); err != nil {
					return nil, err
				}

				if reason := batch.denial(input.CallID, input.Name, input.Arguments); reason != "" {
					// 返回正常的工具结果给模型；这一分支不调用 next。
					err := send(EventToolResult, ToolResultEvent{
						CallID: input.CallID, Name: input.Name, Status: "error", Error: reason,
					})
					if err != nil {
						return nil, err
					}
					return &compose.ToolOutput{Result: reason}, nil
				}

				start := time.Now()
				output, runErr := next(ctx, input)
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if _, interrupted := compose.IsInterruptRerunError(runErr); interrupted {
					return nil, runErr
				}

				result := ToolResultEvent{
					CallID: input.CallID, Name: input.Name,
					Status: "success", LatencyMs: time.Since(start).Milliseconds(),
				}
				if runErr != nil || output == nil {
					// 给网页和模型可读的失败结果，避免把底层请求错误带出去。
					result.Status = "error"
					result.Error = "工具执行失败"
					output = &compose.ToolOutput{Result: "error: tool execution failed"}
				} else {
					result.Output = output.Result
				}

				if err := send(EventToolResult, result); err != nil {
					return nil, err
				}
				return output, nil
			}
		},
	}
}
