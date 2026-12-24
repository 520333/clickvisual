package view

import "time"

const (
	AIEvidenceLog     = "log"
	AIEvidenceSpan    = "span"
	AIEvidenceMetric  = "metric"
	AIEvidenceCompare = "compare"
	AIEvidenceQuery   = "query" // AI 自己发起的查询

	AIEventStage  = "stage"
	AIEventStep   = "step"
	AIEventPing   = "ping"
	AIEventResult = "result"
	AIEventAnswer = "answer"
	AIEventError  = "error"

	AIStageCollect = "collect"
	AIStageThink   = "think"

	TraceStepSlower  = "slower"
	TraceStepNew     = "new"     // 正常链路里没有
	TraceStepMissing = "missing" // 正常链路里有，这次没有
)

const (
	AIQuestionMaxRunes = 500
	AIMaxTurns         = 5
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
		// Question 不为空时是对分析结果的追问
		Question string `json:"question"`
		// Turns 之前的结论和问答，按时间先后。第一条是分析结论，没有问题
		Turns []AITurn `json:"turns" binding:"max=20"`
		// QueryOffset 本次对话已经使用的查询编号
		QueryOffset int `json:"queryOffset"`
	}

	AITurn struct {
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}

	// AIEvent 分析过程中逐行返回的内容，每行一个 JSON
	AIEvent struct {
		Type    string         `json:"type"`
		Stage   string         `json:"stage,omitempty"`
		Step    *AIStep        `json:"step,omitempty"`
		Result  *RespAIAnalyze `json:"result,omitempty"`
		Answer  *RespAIAnswer  `json:"answer,omitempty"`
		Message string         `json:"message,omitempty"`
	}

	// AIStep AI 自己发起的一次查询
	AIStep struct {
		Id        string `json:"id"` // Q1、Q2……
		Tool      string `json:"tool"`
		Arguments string `json:"arguments"`
		Status    string `json:"status"` // running done failed
		CostMs    int64  `json:"costMs"`
	}

	// RespAIAnswer 对追问的回答，纯文本
	RespAIAnswer struct {
		Text  string   `json:"text"`
		Steps []AIStep `json:"steps"`
		Model string   `json:"model"`
	}

	// ServiceMetrics SkyWalking 中一个服务的指标，Instance / Endpoint 只在有值时查询
	ServiceMetrics struct {
		Service  string          `json:"service"`
		Instance string          `json:"instance"`
		Endpoint string          `json:"endpoint"`
		Items    []ServiceMetric `json:"items"`
	}

	// ServiceMetric 没有数据的时间段为 null
	ServiceMetric struct {
		Name   string   `json:"name"`
		Unit   string   `json:"unit"`
		Recent *float64 `json:"recent"` // 出问题前后几分钟的平均值
		Before *float64 `json:"before"` // 再之前一小时的平均值
		Min    float64  `json:"min"`    // 整个时间段内
		Max    float64  `json:"max"`
	}

	// TraceCompare 与同一接口最近的成功链路对比，时间单位毫秒
	TraceCompare struct {
		Service  string             `json:"service"`
		Endpoint string             `json:"endpoint"`
		Samples  int                `json:"samples"`
		Current  int64              `json:"current"`
		Normal   int64              `json:"normal"`
		Steps    []TraceCompareStep `json:"steps"`
	}

	// TraceCompareStep 相同的步骤合并计算。Self 不包含下级步骤的耗时，Normal 为正常链路的中位数
	TraceCompareStep struct {
		Status      string `json:"status"` // slower new missing
		Service     string `json:"service"`
		Type        string `json:"type"`
		Name        string `json:"name"`
		Peer        string `json:"peer"`
		Current     int64  `json:"current"`
		Normal      int64  `json:"normal"`
		CurrentSelf int64  `json:"currentSelf"`
		NormalSelf  int64  `json:"normalSelf"`
		Count       int    `json:"count"`
		NormalCount int    `json:"normalCount"`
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
		Metrics     []ServiceMetrics    `json:"metrics"`
		Compare     *TraceCompare       `json:"compare"` // 没有可对比的正常链路时为 null
		Steps       []AIStep            `json:"steps"`
		// ToolsUnsupported 模型不支持工具调用，没有自己查询
		ToolsUnsupported bool `json:"toolsUnsupported"`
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
		Type    string `json:"type"` // log span metric compare query
		Reason  string `json:"reason"`
		Time    string `json:"time"`
		Service string `json:"service"`
		Level   string `json:"level"`
		Summary string `json:"summary"` // 已脱敏
		SpanKey string `json:"spanKey"` // segmentId:spanId
	}
)
