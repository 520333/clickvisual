package base

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"
	"github.com/spf13/cast"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	"github.com/clickvisual/clickvisual/api/internal/pkg/constx"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
	"github.com/clickvisual/clickvisual/api/internal/service/event"
	"github.com/clickvisual/clickvisual/api/internal/service/inquiry/clickhouse"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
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
)

var analyzeGuard = ai.NewAnalyzeGuard()

// AIAnalyze
// @Tags         LOGSTORE
// @Summary	     用 AI 分析一条链路或一条报错的可能原因
// @Param        id  path int               true "table id"
// @Param        req body view.ReqAIAnalyze true "params"
// @Success      200 {object} core.Res{data=view.RespAIAnalyze}
// @Router       /api/v1/tables/{id}/ai-analyze [post]
func AIAnalyze(c *core.Context) {
	var req view.ReqAIAnalyze
	if err := c.Bind(&req); err != nil {
		c.JSONE(core.CodeErr, "invalid parameter: "+err.Error(), err)
		return
	}
	req.Value = strings.TrimSpace(req.Value)
	id := cast.ToInt(c.Param("id"))
	if id == 0 || (req.IsTrace && (req.Field == "" || req.Value == "")) {
		c.JSONE(core.CodeErr, "params error", nil)
		return
	}
	tableInfo, err := db.TableInfo(invoker.Db, id)
	if err != nil {
		c.JSONE(core.CodeErr, "table not found", err)
		return
	}
	// 与 TableLogs 相同的权限：日志库的查看权限
	if err = permission.Manager.CheckNormalPermission(view.ReqPermission{
		UserId:      c.Uid(),
		ObjectType:  pmsplugin.PrefixInstance,
		ObjectIdx:   strconv.Itoa(tableInfo.Database.Iid),
		SubResource: pmsplugin.Log,
		Acts:        []string{pmsplugin.ActView},
		DomainType:  pmsplugin.PrefixTable,
		DomainId:    strconv.Itoa(tableInfo.ID),
	}); err != nil {
		c.JSONE(1, "permission verification failed", err)
		return
	}
	if !ai.Enabled() {
		c.JSONE(core.CodeErr, "AI 未启用或配置不完整，请联系管理员", nil)
		return
	}
	cacheKey := fmt.Sprintf("%d|%q|%q|%q|%q|%t", id, req.Anchor, req.Message, req.Field, req.Value, req.IsTrace)
	if !req.Refresh {
		if res, ok := analyzeGuard.Get(cacheKey); ok {
			res.Cached = true
			c.JSONOK(res)
			return
		}
	}
	if !analyzeGuard.Allow(c.Uid()) {
		c.JSONE(core.CodeErr, "分析次数过多，请过几分钟再试", nil)
		return
	}
	input, err := collectAnalyzeInput(c, &tableInfo, req)
	if err != nil {
		elog.Error("AIAnalyze", elog.String("step", "collect"), elog.Int("tid", id), elog.FieldErr(err))
		c.JSONE(core.CodeErr, "查询日志失败，详情见后端日志", nil)
		return
	}
	if len(input.Logs) == 0 && len(input.Spans) == 0 {
		c.JSONE(core.CodeErr, "没有找到可以分析的日志或链路", nil)
		return
	}
	// 数据即将发给模型，先留下记录
	event.Event.InquiryCMDB(c.User(), db.OpnTablesAIAnalyze, map[string]interface{}{
		"tid": id, "anchor": req.Anchor, "field": req.Field, "value": req.Value,
		"logs": len(input.Logs), "spans": len(input.Spans),
	})
	res, err := ai.AnalyzeLogs(c.Request.Context(), input, econf.GetStringSlice("aiAnalyze.redactPatterns"))
	if err != nil {
		// 错误里可能带有模型地址，只写日志
		elog.Error("AIAnalyze", elog.String("step", "analyze"), elog.Int("tid", id), elog.FieldErr(err))
		c.JSONE(core.CodeErr, "AI 分析失败，详情见后端日志", nil)
		return
	}
	analyzeGuard.Put(cacheKey, res)
	c.JSONOK(res)
}

func collectAnalyzeInput(c *core.Context, tableInfo *db.BaseTable, req view.ReqAIAnalyze) (input ai.AnalyzeInput, err error) {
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
		historyDone <- analyzeHistory(c.Request.Context(), tableInfo, input)
	}(input)
	if conf := LoadSkywalkingConfig(); req.IsTrace && conf.Enabled() {
		at, errAnchor := clickhouse.ParseContextAnchor(req.Anchor, tableInfo.TimeFieldType)
		if errAnchor != nil {
			at = time.Now()
		}
		spans, errSpans := skywalking.QueryTrace(c.Request.Context(), conf, req.Value, at)
		if errSpans != nil {
			// 没有链路也能只凭日志分析
			elog.Error("AIAnalyze", elog.String("step", "trace"), elog.FieldErr(errSpans))
		}
		input.Spans = spans
	}
	input.History = <-historyDone
	if logsErr != nil && len(input.Spans) == 0 {
		return input, logsErr
	}
	return input, nil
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
