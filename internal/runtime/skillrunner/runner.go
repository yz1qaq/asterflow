package skillrunner

import (
	"context"
	"fmt"
	"strings"

	einoskill "github.com/cloudwego/eino/adk/middlewares/skill"
)

// Spec 只包含运行时需要的技能内容和权限声明。
type Spec struct {
	VersionID              string
	Name                   string
	Description            string
	Body                   string
	AllowedTools           []string
	AllowedKBs             []string
	DisableModelInvocation bool
	RequiresNetwork        bool
}

// Backend 只持有本轮允许模型看到的技能。
type Backend struct {
	specs []Spec
}

func NewBackend(specs []Spec) *Backend {
	cloned := append([]Spec(nil), specs...)
	return &Backend{specs: cloned}
}

// List 只提供名称和描述，供 Eino 生成技能工具说明。
func (b *Backend) List(context.Context) ([]einoskill.FrontMatter, error) {
	out := make([]einoskill.FrontMatter, 0, len(b.specs))

	for _, spec := range b.specs {
		out = append(out, einoskill.FrontMatter{
			Name:        spec.Name,
			Description: spec.Description,
		})
	}

	return out, nil
}

// Find 在指定的技能范围内按名称精确匹配。
func Find(specs []Spec, name string) (Spec, bool) {
	for _, sp := range specs {
		if sp.Name == name {
			return sp, true
		}
	}

	return Spec{}, false
}

func (b *Backend) Get(_ context.Context, name string) (einoskill.Skill, error) {
	// 只在本轮目录中查找，不回数据库查询最新版本。
	spec, ok := Find(b.specs, name)
	if !ok {
		return einoskill.Skill{}, fmt.Errorf("skill %q is not available", name)
	}

	// Eino 用 Content 承载我们保存在 Body 中的正文。
	return einoskill.Skill{
		FrontMatter: einoskill.FrontMatter{
			Name:        spec.Name,
			Description: spec.Description,
		},
		Content: spec.Body,
	}, nil
}

// DetectExplicit 识别消息开头的 /skill name 或 /name。
func DetectExplicit(text string, specs []Spec) (name string, ok bool) {
	//按照空白粉刺,避免空消息访问fields[0]
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return "", false
	}

	// 长写法取第二个词，短写法去掉开头的斜杠。
	if fields[0] == "/skill" && len(fields) >= 2 {
		name = fields[1]
	} else if strings.HasPrefix(fields[0], "/") {
		name = strings.TrimPrefix(fields[0], "/")
	}
	if name == "" {
		return "", false
	}
	// 在 Agent 固定的全部技能里查找，包括只能由用户点名的技能。
	_, ok = Find(specs, name)

	return name, ok
}

// L2Message 将已获准加载的技能正文格式化为工具返回的文本。
func L2Message(spec Spec) string {
	return "[激活技能 " + spec.Name + "]\n\n" + spec.Body
}
