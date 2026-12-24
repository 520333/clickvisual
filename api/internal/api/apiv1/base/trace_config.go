package base

import (
	"net/url"
	"strings"

	"github.com/gotomicro/ego/core/econf"

	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
)

// TraceIdPlaceholder 链路地址模板中的 trace id 占位符
const TraceIdPlaceholder = "{traceId}"

var (
	// defaultTraceFields 日志里可能承载 trace id 的字段，按优先级排列
	defaultTraceFields = []string{"trace_id", "traceId", "traceid", "tid", "TID"}
	// defaultTraceIgnoreValues 不是真实链路的占位值（SkyWalking 未采样 / 无上下文）
	defaultTraceIgnoreValues = []string{"N/A", "Ignored_Trace"}
)

// TraceConfig
// @Tags         LOGSTORE
// @Summary	     日志与链路系统联动的配置
// @Success      200 {object} core.Res{data=view.RespTraceConfig}
// @Router       /api/v1/trace/config [get]
func TraceConfig(c *core.Context) {
	res := LoadTraceConfig()
	res.AIEnabled = ai.Enabled()
	c.JSONOK(res)
}

func LoadTraceConfig() view.RespTraceConfig {
	fields := nonEmptyStrings(econf.GetStringSlice("trace.fields"))
	if len(fields) == 0 {
		fields = defaultTraceFields
	}
	ignoreValues := nonEmptyStrings(econf.GetStringSlice("trace.ignoreValues"))
	if len(ignoreValues) == 0 {
		ignoreValues = defaultTraceIgnoreValues
	}
	return view.RespTraceConfig{
		SkywalkingURL: sanitizeTraceURLTemplate(econf.GetString("trace.skywalkingUrl")),
		DetailEnabled: LoadSkywalkingConfig().Enabled(),
		Fields:        fields,
		IgnoreValues:  ignoreValues,
	}
}

// sanitizeTraceURLTemplate 只接受带 {traceId} 占位符的 http/https 地址，其他一律视为未配置，
// 避免配置错误时前端拼出 javascript: 之类的链接。
func sanitizeTraceURLTemplate(tpl string) string {
	tpl = strings.TrimSpace(tpl)
	if tpl == "" || !strings.Contains(tpl, TraceIdPlaceholder) {
		return ""
	}
	u, err := url.Parse(strings.ReplaceAll(tpl, TraceIdPlaceholder, "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return tpl
}

func nonEmptyStrings(items []string) []string {
	res := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			res = append(res, item)
		}
	}
	return res
}
