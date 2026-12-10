package mockchat

import (
	"strings"
	"testing"
)

func TestTaskInputUsesFormValuesForToolSelection(t *testing.T) {
	form := "# 跨境供应链协同任务\n\n- 任务类型：inventory_transfer\n- 主资源标识：TTS-20260801-1001\n- 业务目标：跨仓调拨\n- 执行模式：execute_after_approval\n\n请检查账单、退款或结算申诉。\n\n# 补充说明\n\n优先检查洛杉矶仓"
	intent := TaskInput(form)
	for _, wanted := range []string{"TTS-20260801-1001", "调拨", "提交", "洛杉矶仓"} {
		if !strings.Contains(intent, wanted) {
			t.Fatalf("missing operator choice %q in %q", wanted, intent)
		}
	}
	if strings.Contains(intent, "结算") || strings.Contains(intent, "退款") {
		t.Fatalf("template boilerplate changed business intent: %q", intent)
	}
	analysis := strings.Replace(form, "execute_after_approval", "analyze_only", 1)
	if text := TaskInput(analysis); !strings.Contains(text, "analyze_only") || strings.Contains(text, "提交") {
		t.Fatalf("form lost read-only execution mode: %q", text)
	}
	const freeText = "分析账单 STMT-2026-31"
	if got := TaskInput(freeText); got != freeText {
		t.Fatalf("free-form chat changed: %q", got)
	}
}
