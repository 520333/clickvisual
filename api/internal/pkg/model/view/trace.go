package view

type (
	// ReqTraceDetail 查询一条链路的调用详情
	ReqTraceDetail struct {
		TraceId string `form:"traceId" binding:"required,max=256"`
		// Anchor 日志的 _time_nanosecond_ 或 _time_second_，用来确定链路的时间范围
		Anchor string `form:"anchor"`
	}

	RespTraceDetail struct {
		Spans []TraceSpan `json:"spans"`
	}

	// TraceSpan 与 SkyWalking query-protocol 的 Span 对应
	TraceSpan struct {
		TraceId             string          `json:"traceId"`
		SegmentId           string          `json:"segmentId"`
		SpanId              int             `json:"spanId"`
		ParentSpanId        int             `json:"parentSpanId"`
		Refs                []TraceSpanRef  `json:"refs"`
		ServiceCode         string          `json:"serviceCode"`
		ServiceInstanceName string          `json:"serviceInstanceName"`
		StartTime           int64           `json:"startTime"` // 毫秒
		EndTime             int64           `json:"endTime"`   // 毫秒
		EndpointName        string          `json:"endpointName"`
		Type                string          `json:"type"` // Entry Exit Local
		Peer                string          `json:"peer"`
		Component           string          `json:"component"`
		IsError             bool            `json:"isError"`
		Layer               string          `json:"layer"`
		Tags                []TraceKeyValue `json:"tags"`
		Logs                []TraceSpanLog  `json:"logs"`
	}

	TraceSpanRef struct {
		TraceId         string `json:"traceId"`
		ParentSegmentId string `json:"parentSegmentId"`
		ParentSpanId    int    `json:"parentSpanId"`
		Type            string `json:"type"`
	}

	TraceSpanLog struct {
		Time int64           `json:"time"`
		Data []TraceKeyValue `json:"data"`
	}

	TraceKeyValue struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
)
