package ai

import (
	"fmt"
	"strings"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

var metricNames = map[string]string{
	"service_resp_time":              "响应时间",
	"service_sla":                    "成功率",
	"service_cpm":                    "每分钟调用次数",
	"endpoint_resp_time":             "接口响应时间",
	"endpoint_sla":                   "接口成功率",
	"endpoint_cpm":                   "接口每分钟调用次数",
	"instance_jvm_cpu":               "CPU",
	"instance_jvm_memory_heap":       "堆内存",
	"instance_jvm_memory_heap_max":   "堆内存上限",
	"instance_jvm_old_gc_time":       "老年代 GC 每分钟耗时",
	"instance_jvm_young_gc_time":     "新生代 GC 每分钟耗时",
	"instance_jvm_thread_live_count": "线程数",
}

func metricValue(value float64, unit string) string {
	switch unit {
	case "bytes":
		return fmt.Sprintf("%.0fMB", value/(1<<20))
	case "%":
		return fmt.Sprintf("%.2f%%", value)
	case "ms", "ms/min":
		return fmt.Sprintf("%.0fms", value)
	}
	return fmt.Sprintf("%.0f", value)
}

// MetricsLegend explains the numbers of MetricsText
const MetricsLegend = "数值为问题前后 5 分钟的平均值，括号内为之前 1 小时的平均值和整个时间段的最低~最高"

// MetricsText describes the metrics of one service in a line
func MetricsText(m view.ServiceMetrics) string {
	parts := make([]string, 0, len(m.Items))
	for _, item := range m.Items {
		name := metricNames[item.Name]
		if name == "" {
			name = item.Name
		}
		recent, before := "无数据", "无数据"
		if item.Recent != nil {
			recent = metricValue(*item.Recent, item.Unit)
		}
		if item.Before != nil {
			before = metricValue(*item.Before, item.Unit)
		}
		if recent == "无数据" && before == "无数据" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s（之前 %s，%s~%s）",
			name, recent, before, metricValue(item.Min, item.Unit), metricValue(item.Max, item.Unit)))
	}
	text := strings.Join(parts, "；")
	if m.Endpoint != "" {
		text = "接口 " + m.Endpoint + "：" + text
	}
	if m.Instance != "" {
		text = "实例 " + m.Instance + "，" + text
	}
	return text
}

func metricEvidence(metrics []view.ServiceMetrics, redact *redactor) []evidenceItem {
	items := make([]evidenceItem, 0, len(metrics))
	for i, m := range metrics {
		if len(m.Items) == 0 {
			continue
		}
		text := redact.text(MetricsText(m))
		items = append(items, evidenceItem{
			AIAnalyzeEvidence: view.AIAnalyzeEvidence{Type: view.AIEvidenceMetric, Service: redact.text(m.Service), Summary: text},
			priority:          prioritySlow,
			order:             float64(i),
			text:              text,
			repeat:            1,
		})
	}
	return items
}

func compareEvidence(c *view.TraceCompare, redact *redactor) []evidenceItem {
	if c == nil {
		return nil
	}
	var items []evidenceItem
	add := func(service, text string) {
		text = redact.text(text)
		items = append(items, evidenceItem{
			AIAnalyzeEvidence: view.AIAnalyzeEvidence{Type: view.AIEvidenceCompare, Service: redact.text(service), Summary: text},
			priority:          prioritySlow,
			order:             float64(len(items)),
			text:              text,
			repeat:            1,
		})
	}
	add(c.Service, fmt.Sprintf("整体：接口 %s 本次 %dms，正常约 %dms（取最近 %d 条成功链路的中位数）", c.Endpoint, c.Current, c.Normal, c.Samples))
	for _, step := range c.Steps {
		name := fmt.Sprintf("%s（%s", step.Name, step.Type)
		if step.Peer != "" && step.Peer != step.Name {
			name += "，对端 " + step.Peer
		}
		name += "）"
		switch step.Status {
		case view.TraceStepMissing:
			add(step.Service, fmt.Sprintf("正常链路有、本次没有的步骤：%s，正常约 %dms", name, step.Normal))
		case view.TraceStepNew:
			add(step.Service, fmt.Sprintf("正常链路没有、本次多出的步骤：%s，%dms，%d 次", name, step.Current, step.Count))
		default:
			add(step.Service, fmt.Sprintf("变慢的步骤：%s，不含下级步骤本次 %dms、正常 %dms；含下级本次 %dms、正常 %dms；次数本次 %d、正常 %d",
				name, step.CurrentSelf, step.NormalSelf, step.Current, step.Normal, step.Count, step.NormalCount))
		}
	}
	return items
}

func redactMetrics(metrics []view.ServiceMetrics, redact *redactor) []view.ServiceMetrics {
	res := make([]view.ServiceMetrics, 0, len(metrics))
	for _, m := range metrics {
		if len(m.Items) == 0 {
			continue
		}
		m.Service, m.Instance, m.Endpoint = redact.text(m.Service), redact.text(m.Instance), redact.text(m.Endpoint)
		res = append(res, m)
	}
	return res
}

func redactCompare(c *view.TraceCompare, redact *redactor) *view.TraceCompare {
	if c == nil {
		return nil
	}
	res := *c
	res.Service, res.Endpoint = redact.text(c.Service), redact.text(c.Endpoint)
	res.Steps = make([]view.TraceCompareStep, 0, len(c.Steps))
	for _, step := range c.Steps {
		step.Service, step.Name, step.Peer = redact.text(step.Service), redact.text(step.Name), redact.text(step.Peer)
		res.Steps = append(res.Steps, step)
	}
	return &res
}
