package view

const (
	AIEvidenceLog  = "log"
	AIEvidenceSpan = "span"
)

type (
	// ReqAIAnalyze 分析一条链路或一条报错。日志内容由后端重新查询，不接受前端传入
	ReqAIAnalyze struct {
		// Anchor 日志的 _time_nanosecond_ 或 _time_second_
		Anchor string `json:"anchor" binding:"required"`
		// Message 只用来在同一时刻的多条日志里认出选中的那条，不会发给模型
		Message string `json:"message"`
		// Field / Value 限定范围：有链路时是 trace id 字段，否则是日志来源（如 hostname）
		Field string `json:"field"`
		Value string `json:"value" binding:"max=256"`
		// IsTrace 为 true 时 Value 是 trace id
		IsTrace bool `json:"isTrace"`
		// Refresh 不使用缓存的结果
		Refresh bool `json:"refresh"`
	}

	RespAIAnalyze struct {
		Conclusion  string              `json:"conclusion"`
		Confidence  string              `json:"confidence"` // high medium low
		Evidence    []AIAnalyzeEvidence `json:"evidence"`
		Suggestions []string            `json:"suggestions"`
		Unknowns    []string            `json:"unknowns"`
		Model       string              `json:"model"`
		LogCount    int                 `json:"logCount"`  // 参与分析的日志数
		SpanCount   int                 `json:"spanCount"` // 参与分析的链路步骤数
		Cached      bool                `json:"cached"`
	}

	AIAnalyzeEvidence struct {
		Id      string `json:"id"`
		Type    string `json:"type"` // log span
		Reason  string `json:"reason"`
		Time    string `json:"time"`
		Service string `json:"service"`
		Level   string `json:"level"`
		Summary string `json:"summary"` // 已脱敏
		SpanKey string `json:"spanKey"` // segmentId:spanId
	}
)
