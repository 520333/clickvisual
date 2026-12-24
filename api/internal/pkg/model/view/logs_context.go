package view

const (
	LogsContextDefaultSize   = 50
	LogsContextMaxSize       = 500
	LogsContextDefaultWindow = 3600      // seconds
	LogsContextMaxWindow     = 24 * 3600 // seconds
)

// ReqLogsContext 查询某条日志前后的上下文日志（类似 Kibana 的 View surrounding documents）
type ReqLogsContext struct {
	// Anchor 定位日志的时间值，前端直接传日志里的 _time_nanosecond_（优先）或 _time_second_。
	// 支持 RFC3339 / "2006-01-02 15:04:05.999" 字符串，或 unix 秒 / 毫秒数字
	Anchor string `form:"anchor" binding:"required"`
	// Field / Value 可选，限定"同一来源"，如 hostname = 'pod-xxx'。Field 必须是表中真实存在的列
	Field string `form:"field"`
	Value string `form:"value"`
	// Before / After 向前（含定位行）/ 向后各取多少行，默认 50，最大 500
	Before int `form:"before"`
	After  int `form:"after"`
	// Window 单侧时间窗口（秒），只在 anchor±window 范围内查找，默认 3600，最大 86400
	Window int64 `form:"window"`
}

// Normalize 补默认值并限制上限
func (r *ReqLogsContext) Normalize() {
	r.Before = clampContextSize(r.Before)
	r.After = clampContextSize(r.After)
	switch {
	case r.Window <= 0:
		r.Window = LogsContextDefaultWindow
	case r.Window > LogsContextMaxWindow:
		r.Window = LogsContextMaxWindow
	}
}

func clampContextSize(n int) int {
	switch {
	case n <= 0:
		return LogsContextDefaultSize
	case n > LogsContextMaxSize:
		return LogsContextMaxSize
	}
	return n
}

type RespLogsContext struct {
	// Before 定位时间及之前的日志（含定位行本身），按时间升序
	Before []map[string]interface{} `json:"before"`
	// After 定位时间之后的日志，按时间升序
	After     []map[string]interface{} `json:"after"`
	Field     string                   `json:"field"`
	Value     string                   `json:"value"`
	Window    int64                    `json:"window"`
	BeforeSQL string                   `json:"beforeSql"`
	AfterSQL  string                   `json:"afterSql"`
	Cost      int64                    `json:"cost"`
}

// RespTraceConfig 日志与链路系统联动的配置
type RespTraceConfig struct {
	// SkywalkingURL 链路详情地址模板，{traceId} 会被替换；为空表示未配置
	SkywalkingURL string `json:"skywalkingUrl"`
	// DetailEnabled 是否可以在本系统内查看链路详情（已配置 OAP 地址）
	DetailEnabled bool `json:"detailEnabled"`
	// AIEnabled 是否可以使用 AI 分析
	AIEnabled bool `json:"aiEnabled"`
	// Fields 承载 trace id 的日志字段，按优先级排列
	Fields []string `json:"fields"`
	// IgnoreValues 不代表真实链路的占位值
	IgnoreValues []string `json:"ignoreValues"`
}
