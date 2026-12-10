package mockchat

import "strings"

// TaskInput extracts operator choices from the four seeded forms. Static instructions
// mention several alternative actions, so they cannot decide which business tool runs.
func TaskInput(raw string) string {
	body, extra, _ := strings.Cut(raw, "\n\n# 补充说明\n\n")
	title, fields, _ := strings.Cut(strings.TrimSpace(body), "\n")
	switch title {
	case "# 跨境商品运营诊断任务", "# 跨境供应链协同任务", "# 保险理赔审核任务", "# 保险反欺诈分析任务":
	default:
		return raw
	}
	var values []string
	mode := ""
	for _, line := range strings.Split(fields, "\n") {
		field, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		if !ok {
			continue
		}
		key, value, ok := strings.Cut(strings.Replace(field, "：", ":", 1), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "任务类型", "订单号", "主资源标识", "理赔案件号", "业务目标", "审核目标", "分析目标", "操作员要求":
			values = append(values, value)
		case "执行模式":
			mode = value
		}
	}
	values = append(values, extra)
	switch mode {
	case "prepare_action", "execute_after_approval":
		values = append(values, "提交")
	default:
		values = append(values, "执行模式：analyze_only")
	}
	return strings.Join(values, "\n")
}
