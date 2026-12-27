// Package metrics 统一定义 AsterFlow 的 Prometheus 指标。
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// SkillTriggers 统计当前进程中技能进入 L2 的总次数。
var SkillTriggers = promauto.NewCounter(prometheus.CounterOpts{
	Name: "asterflow_skill_triggers_total",
	Help: "Total number of skill (L2) activations.",
})
