package view

import "time"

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
		History     *LogHistory         `json:"history"` // 同类日志的历史统计，没有时为 null
	}

	// ReqLogHistory 统计某一时刻之前 Span 时间内的同类日志
	ReqLogHistory struct {
		At       time.Time
		Span     time.Duration
		Column   string
		Contains []string // 同类日志在 Column 里都包含的文字
		GroupBy  []string
	}

	// LogHistory 时间都是 unix 秒，区间左闭右开
	LogHistory struct {
		Contains     []string          `json:"contains"`
		Start        int64             `json:"start"`
		End          int64             `json:"end"`
		At           int64             `json:"at"`
		Total        uint64            `json:"total"`
		First        int64             `json:"first"`
		Last         int64             `json:"last"`
		LastHour     uint64            `json:"lastHour"`
		LastDay      uint64            `json:"lastDay"`
		Yesterday    uint64            `json:"yesterday"` // 昨天同一小时
		HasYesterday bool              `json:"hasYesterday"`
		After        uint64            `json:"after"`
		Groups       []LogHistoryGroup `json:"groups"`
	}

	LogHistoryGroup struct {
		Field string           `json:"field"`
		Items []LogHistoryItem `json:"items"`
	}

	LogHistoryItem struct {
		Value string `json:"value"`
		Count uint64 `json:"count"`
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
