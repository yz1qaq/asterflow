package engine

import (
	"context"
	"fmt"

	"github.com/yz1qaq/asterflow/internal/infrastructure/metrics"

	"github.com/cloudwego/eino/adk"
	einoskill "github.com/cloudwego/eino/adk/middlewares/skill"
	"github.com/cloudwego/eino/schema"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/runtime/skillrunner"
)

// explicitSkillFromMessages 只检查最近一条用户消息。
func explicitSkillFromMessages(messages []*schema.Message, specs []skillrunner.Spec) (string, bool) {
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg == nil || msg.Role != schema.User {
			continue
		}
		return skillrunner.DetectExplicit(msg.Content, specs)
	}
	return "", false
}

// skillBackendForTurn 返回本轮点名的技能和供 Eino 使用的技能目录。
func skillBackendForTurn(messages []*schema.Message, specs []skillrunner.Spec) (string, *skillrunner.Backend) {
	//默认只向模型展示允许自主选择的技能
	visible := make([]skillrunner.Spec, 0, len(specs))
	for _, spec := range specs {
		if spec.DisableModelInvocation == false {
			visible = append(visible, spec)
		}
	}
	// 从完整快照识别用户点名的技能，未命中的名称不能进入提示词。
	explicit, ok := explicitSkillFromMessages(messages, specs)
	if !ok {
		explicit = ""
	} else if _, exists := skillrunner.Find(visible, explicit); !exists { //判断是否已经在visible中,避免重复添加
		//仅给本轮补入用户选中的技能,不改变原快照
		if spec, found := skillrunner.Find(specs, explicit); found {
			visible = append(visible, spec)
		}
	}
	//没有可用的技能时,后续跳过Eino skill中间件
	if len(visible) == 0 {
		return "", nil
	}

	return explicit, skillrunner.NewBackend(visible)
}

// configureSkills 把本轮技能目录挂载到 Eino Agent。
func (e *Executor) configureSkills(
	ctx context.Context,
	config *adk.ChatModelAgentConfig,
	messages []*schema.Message,
	in RunInput,
	batch *toolBatchGuard,
	send func(EventType, any) error,
) (bool, error) {
	// 获取用户明确指定的技能和本轮可见的技能目录。
	exp, backend := skillBackendForTurn(messages, in.Skills)
	if backend == nil {
		return false, nil
	}

	if exp != "" {
		config.Instruction += fmt.Sprintf(
			"\n\n用户已显式选择 Skill %q。先调用 skill 工具加载该 Skill，再处理用户请求。",
			exp,
		)
	}

	handler, err := einoskill.NewMiddleware(ctx, &einoskill.Config{
		Backend:    backend,
		UseChinese: true,

		BuildContent: func(
			toolCtx context.Context,
			loaded einoskill.Skill,
			_ string,
		) (string, error) {
			// 从本轮固定的技能快照中获取具体版本。
			spec, ok := skillrunner.Find(in.Skills, loaded.Name)
			if !ok {
				return "", fmt.Errorf(
					"skill %q is not part of the pinned agent version",
					loaded.Name,
				)
			}

			// 校验技能联网权限。
			if spec.RequiresNetwork && !in.AllowNetwork {
				return fmt.Sprintf(
					"技能 %q 需要网络访问,当前agent 版本未授权网络",
					spec.Name,
				), nil
			}

			// 激活技能，收窄后续工具调用权限。
			batch.activateSkill(spec)

			metrics.SkillTriggers.Inc()

			// 通知客户端技能已触发。
			if err := send(
				EventSkillTrigger,
				map[string]string{"name": spec.Name},
			); err != nil {
				return "", fmt.Errorf("%w: %w", errSkillTrigger, err)
			}

			// 新增：记录本轮实际加载的技能版本。
			if e.audit != nil {
				source := "model"

				// 用户点名的技能与实际加载的技能一致时，
				// 才算用户主动触发。
				if exp == spec.Name {
					source = "user"
				}

				e.audit.RecordSkillTrigger(
					toolCtx,
					domain.SkillTriggerInput{
						WorkspaceID:    in.WorkspaceID,
						ConversationID: in.ConversationID,
						SkillVersionID: spec.VersionID,
						SkillName:      spec.Name,
						Source:         source,
					},
				)
			}

			// 将技能正文返回给模型。
			return skillrunner.L2Message(spec), nil
		},
	})

	if err != nil {
		return false, fmt.Errorf("create skill middleware: %w", err)
	}

	config.Handlers = append(config.Handlers, handler)

	return true, nil
}
