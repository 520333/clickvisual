package base

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"

	"github.com/clickvisual/clickvisual/api/internal/pkg/constx"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
	"github.com/clickvisual/clickvisual/api/internal/service/inquiry/clickhouse"
	"github.com/clickvisual/clickvisual/api/internal/service/skywalking"
)

const (
	analyzeTraceSideSize  = 500
	analyzeTraceWindow    = 1800
	analyzeSingleSideSize = 30
	analyzeSingleWindow   = 300

	// 历史统计先查 7 天，超时再查 25 小时（刚好包含昨天同一小时）
	historyLongSpan     = 7 * 24 * time.Hour
	historyShortSpan    = 25 * time.Hour
	historyQueryTimeout = 8 * time.Second

	insightTimeout  = 15 * time.Second
	insightServices = 3
)

// CollectAnalyzeInput 查询分析需要的日志、链路、历史统计、服务指标和正常链路对比。
// 除日志外的内容查询失败时只记录日志，不影响分析。调用方负责检查日志库的权限
func CollectAnalyzeInput(ctx context.Context, tableInfo *db.BaseTable, req view.ReqAIAnalyze) (input ai.AnalyzeInput, err error) {
	logsReq := view.ReqLogsContext{
		Anchor: req.Anchor, Field: req.Field, Value: req.Value,
		Before: analyzeSingleSideSize, After: analyzeSingleSideSize, Window: analyzeSingleWindow,
	}
	if req.IsTrace {
		logsReq.Before, logsReq.After, logsReq.Window = analyzeTraceSideSize, analyzeTraceSideSize, analyzeTraceWindow
	}
	logs, logsErr := analyzeLogs(tableInfo, logsReq)
	input.Logs = logs
	input.IsTarget = func(log map[string]interface{}) bool {
		return ai.LogTime(log) == req.Anchor && (req.Message == "" || ai.LogMessage(log) == req.Message)
	}
	if tableInfo.CreateType == constx.TableCreateTypeExist {
		input.RawField = tableInfo.RawLogField
	}
	historyDone := make(chan *view.LogHistory, 1)
	go func(input ai.AnalyzeInput) {
		historyDone <- analyzeHistory(ctx, tableInfo, input)
	}(input)
	if conf := LoadSkywalkingConfig(); req.IsTrace && conf.Enabled() {
		at, errAnchor := clickhouse.ParseContextAnchor(req.Anchor, tableInfo.TimeFieldType)
		if errAnchor != nil {
			at = time.Now()
		}
		spans, errSpans := skywalking.QueryTrace(ctx, conf, req.Value, at)
		if errSpans != nil {
			// 没有链路也能只凭日志分析
			elog.Error("AIAnalyze", elog.String("step", "trace"), elog.FieldErr(errSpans))
		}
		input.Spans = spans
		input.Metrics, input.Compare = traceInsights(ctx, conf, spans, at)
	}
	input.History = <-historyDone
	if logsErr != nil && len(input.Spans) == 0 {
		return input, logsErr
	}
	return input, nil
}

// traceInsights 查询链路上主要服务的指标，并与正常链路对比
func traceInsights(ctx context.Context, conf skywalking.Config, spans []view.TraceSpan, at time.Time) ([]view.ServiceMetrics, *view.TraceCompare) {
	if len(spans) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, insightTimeout)
	defer cancel()
	var wg sync.WaitGroup
	run := func(step string, f func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				// 在单独的 goroutine 里运行，panic 会让整个进程退出
				if r := recover(); r != nil {
					elog.Error("AIAnalyze", elog.String("step", step), elog.Any("panic", r))
				}
			}()
			if err := f(); err != nil {
				elog.Warn("AIAnalyze", elog.String("step", step), elog.FieldErr(err))
			}
		}()
	}
	targets := skywalking.MetricTargets(spans, insightServices)
	metrics := make([]view.ServiceMetrics, len(targets))
	for i, target := range targets {
		i, target := i, target
		run("metrics", func() (err error) {
			metrics[i], err = skywalking.QueryServiceMetrics(ctx, conf, target.Service, target.Instance, target.Endpoint, at)
			return err
		})
	}
	var compare *view.TraceCompare
	run("compare", func() (err error) {
		compare, err = skywalking.CompareTrace(ctx, conf, spans, at)
		return err
	})
	wg.Wait()
	return metrics, compare
}

type logHistoryGetter interface {
	LogHistory(ctx context.Context, param view.ReqQuery, req view.ReqLogHistory) (*view.LogHistory, error)
}

// analyzeHistory 统计同类日志的历史情况，失败时返回 nil，不影响分析
func analyzeHistory(ctx context.Context, tableInfo *db.BaseTable, input ai.AnalyzeInput) (res *view.LogHistory) {
	defer func() {
		// 在单独的 goroutine 里运行，panic 会让整个进程退出
		if r := recover(); r != nil {
			elog.Error("AIAnalyze", elog.String("step", "history"), elog.Any("panic", r))
			res = nil
		}
	}()
	similar, ok := ai.SimilarLogs(input)
	if !ok {
		return nil
	}
	param := contextParam(tableInfo)
	at, err := clickhouse.ParseContextAnchor(similar.Time, tableInfo.TimeFieldType)
	if err != nil {
		return nil
	}
	op, err := service.InstanceManager.Load(tableInfo.Database.Iid)
	if err != nil {
		return nil
	}
	getter, ok := op.(logHistoryGetter)
	if !ok {
		return nil
	}
	for _, span := range historySpans(econf.GetInt64("app.queryLimitHours")) {
		queryCtx, cancel := context.WithTimeout(ctx, historyQueryTimeout)
		res, err = getter.LogHistory(queryCtx, param, view.ReqLogHistory{
			At: at, Span: span, Column: similar.Column, Contains: similar.Contains, GroupBy: similar.GroupBy,
		})
		cancel()
		if err == nil {
			return res
		}
		elog.Warn("AIAnalyze", elog.String("step", "history"), elog.Int("tid", tableInfo.ID), elog.FieldErr(err))
	}
	return nil
}

// historySpans 不超过系统限制的查询时长
func historySpans(limitHours int64) []time.Duration {
	spans := make([]time.Duration, 0, 2)
	for _, span := range []time.Duration{historyLongSpan, historyShortSpan} {
		// 还会查之后的 1 小时
		if limit := time.Duration(limitHours)*time.Hour - time.Hour; limitHours > 0 && span > limit {
			span = limit
		}
		if span >= time.Hour && (len(spans) == 0 || span < spans[len(spans)-1]) {
			spans = append(spans, span)
		}
	}
	return spans
}

func analyzeLogs(tableInfo *db.BaseTable, req view.ReqLogsContext) ([]map[string]interface{}, error) {
	op, err := service.InstanceManager.Load(tableInfo.Database.Iid)
	if err != nil {
		return nil, errors.New("datasource connection failed")
	}
	return QueryContextLogs(op, tableInfo, req)
}

// QueryContextLogs 按时间顺序返回某个时间点前后的日志，op 是日志库所在的数据源
func QueryContextLogs(op interface{}, tableInfo *db.BaseTable, req view.ReqLogsContext) ([]map[string]interface{}, error) {
	param := contextParam(tableInfo)
	getter, ok := op.(logsContextGetter)
	if !ok {
		return nil, errors.New("the datasource of this log library does not support log context")
	}
	res, err := getter.GetLogsContext(param, tableInfo.ID, req)
	if err != nil {
		return nil, err
	}
	// 转成和前端看到的一样的 JSON 值，时间才能对得上
	raw, err := json.Marshal(append(res.Before, res.After...))
	if err != nil {
		return nil, err
	}
	logs := make([]map[string]interface{}, 0)
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	err = decoder.Decode(&logs)
	return logs, err
}

func contextParam(tableInfo *db.BaseTable) view.ReqQuery {
	param := view.ReqQuery{
		Tid:           tableInfo.ID,
		Database:      tableInfo.Database.Name,
		Table:         tableInfo.Name,
		TimeField:     db.TimeFieldSecond,
		TimeFieldType: tableInfo.TimeFieldType,
	}
	if tableInfo.CreateType == constx.TableCreateTypeExist && tableInfo.TimeField != "" {
		param.TimeField = tableInfo.TimeField
	}
	return param
}
