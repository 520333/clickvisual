package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"

	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/base"
	"github.com/clickvisual/clickvisual/api/internal/invoker"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/inquiry/clickhouse"
	"github.com/clickvisual/clickvisual/api/internal/service/mcp"
	"github.com/clickvisual/clickvisual/api/internal/service/querycompile"
	"github.com/clickvisual/clickvisual/api/internal/service/querytoken"
	"github.com/clickvisual/clickvisual/api/internal/service/skywalking"
)

const (
	mcpDefaultMinutes  = 60
	mcpDefaultMaxHours = 24
	mcpDefaultLogs     = 20
	mcpMaxLogs         = 100
	mcpMaxPage         = 100
	mcpMaxFilters      = 20
	mcpMaxInValues     = 100
	mcpContextLogs     = 20
	mcpContextWindow   = 3600
	mcpMaxSpans        = 200
	mcpMaxTraceID      = 200
	mcpMaxTextRunes    = 2000
	mcpMaxResultBytes  = 60 << 10
	mcpRawLogColumn    = "_raw_log_"
)

type mcpObject = map[string]interface{}

func mcpSchema(required []string, properties mcpObject) mcpObject {
	schema := mcpObject{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func mcpProperty(typ, description string) mcpObject {
	return mcpObject{"type": typ, "description": description}
}

// mcpQueryProperties are shared by the tools that search a time range
func mcpQueryProperties(extra mcpObject) mcpObject {
	properties := mcpObject{
		"library_id":   mcpProperty("integer", "日志库 id，来自 list_log_libraries"),
		"last_minutes": mcpProperty("integer", "查询最近多少分钟，默认 60。给出 start_time 时忽略"),
		"start_time":   mcpProperty("string", "开始时间，如 2026-01-02T15:04:05+08:00；不带时区时按服务器时区"),
		"end_time":     mcpProperty("string", "结束时间，格式同上，默认为当前时间"),
		"keyword":      mcpProperty("string", "日志原文中包含的文本，区分大小写，% 和 _ 是通配符"),
		"filters": mcpObject{
			"type":        "array",
			"description": "过滤条件，各条件之间为 AND",
			"maxItems":    mcpMaxFilters,
			"items": mcpSchema([]string{"field", "operator", "value"}, mcpObject{
				"field":    mcpProperty("string", "字段名；不在字段列表里的名称会当作日志 JSON 中的路径，如 user.id"),
				"operator": mcpObject{"type": "string", "enum": []string{"=", "!=", "contains", "not_contains", ">", ">=", "<", "<=", "in"}},
				"value":    mcpObject{"description": "值；operator 为 in 时传数组。JSON 路径的值是数字时请传数字而不是字符串"},
			}),
		},
	}
	for name, property := range extra {
		properties[name] = property
	}
	return properties
}

var mcpReadOnly = mcpObject{"readOnlyHint": true, "openWorldHint": false}

var mcpTools = []mcp.Tool{
	{
		Name: "list_log_libraries", Title: "日志库列表",
		Description: "列出当前令牌可以查询的日志库。传 library_id 时返回该日志库的字段名和类型。同时返回服务器当前时间。",
		InputSchema: mcpSchema(nil, mcpObject{"library_id": mcpProperty("integer", "日志库 id，不传则只列出日志库")}),
		Annotations: mcpReadOnly,
	},
	{
		Name: "search_logs", Title: "搜索日志",
		Description: "按时间、关键字和字段搜索日志，最新的在前，返回匹配总数 total 和当前页的日志。",
		InputSchema: mcpSchema([]string{"library_id"}, mcpQueryProperties(mcpObject{
			"limit":  mcpProperty("integer", fmt.Sprintf("每页条数，默认 %d，最大 %d", mcpDefaultLogs, mcpMaxLogs)),
			"page":   mcpProperty("integer", "页码，从 1 开始"),
			"fields": mcpObject{"type": "array", "items": mcpObject{"type": "string"}, "description": "只返回这些字段，可以减少内容；不传则返回全部"},
		})),
		Annotations: mcpReadOnly,
	},
	{
		Name: "count_logs", Title: "统计日志数量",
		Description: "统计匹配的日志数量。传 group_by 时返回该字段出现最多的值及各自的数量，适合查看报错集中在哪个服务或级别。",
		InputSchema: mcpSchema([]string{"library_id"}, mcpQueryProperties(mcpObject{
			"group_by": mcpProperty("string", "分组字段，如级别或服务名；JSON 路径只支持值为字符串的字段"),
			"limit":    mcpProperty("integer", "返回多少个值，默认 10，最大 50"),
		})),
		Annotations: mcpReadOnly,
	},
	{
		Name: "get_log_context", Title: "日志上下文",
		Description: "查看某条日志前后的日志，按时间先后排列。",
		InputSchema: mcpSchema([]string{"library_id", "time"}, mcpObject{
			"library_id": mcpProperty("integer", "日志库 id"),
			"time":       mcpProperty("string", "这条日志的时间，优先用日志里的 _time_nanosecond_，其次 _time_second_ 或时间字段的原值"),
			"field":      mcpProperty("string", "限定来源的字段，如 hostname 或 _pod_name_，必须在字段列表里"),
			"value":      mcpProperty("string", "上述字段的值"),
			"before":     mcpProperty("integer", fmt.Sprintf("之前的条数，默认 %d，最大 %d", mcpContextLogs, mcpMaxLogs)),
			"after":      mcpProperty("integer", fmt.Sprintf("之后的条数，默认 %d，最大 %d", mcpContextLogs, mcpMaxLogs)),
		}),
		Annotations: mcpReadOnly,
	},
	{
		Name: "get_trace", Title: "链路详情",
		Description: "按 trace id 查看 SkyWalking 中的调用步骤（耗时、报错）以及该日志库中属于这条链路的日志。",
		InputSchema: mcpSchema([]string{"library_id", "trace_id"}, mcpObject{
			"library_id": mcpProperty("integer", "日志库 id"),
			"trace_id":   mcpProperty("string", "链路 id"),
			"time":       mcpProperty("string", "链路发生的大致时间，查看较早的链路时必填；不传则查找最近的"),
		}),
		Annotations: mcpReadOnly,
	},
}

// mcpText accepts a number too, models often send a unix time without quotes
type mcpText string

func (t *mcpText) UnmarshalJSON(raw []byte) error {
	var value interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	switch v := value.(type) {
	case nil:
	case string:
		*t = mcpText(strings.TrimSpace(v))
	case json.Number:
		*t = mcpText(v)
	default:
		return fmt.Errorf("a string is required")
	}
	return nil
}

type mcpFilter struct {
	Field    string      `json:"field"`
	Operator string      `json:"operator"`
	Value    interface{} `json:"value"`
}

type mcpQueryArgs struct {
	LibraryID   int         `json:"library_id"`
	LastMinutes int         `json:"last_minutes"`
	StartTime   mcpText     `json:"start_time"`
	EndTime     mcpText     `json:"end_time"`
	Keyword     string      `json:"keyword"`
	Filters     []mcpFilter `json:"filters"`
	Limit       int         `json:"limit"`
}

func mcpDecode(raw json.RawMessage, target interface{}) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return mcpErrorf("参数错误：%s", err)
	}
	return nil
}

func mcpClamp(value, fallback, max int) int {
	if value <= 0 {
		return fallback
	}
	if value > max {
		return max
	}
	return value
}

type mcpDatasource interface {
	sqlExecutor
	ListColumn(database, table string, isTimeField bool) ([]*view.RespColumn, error)
}

// loadMCPDatasource is replaced in tests
var loadMCPDatasource = func(iid int) (mcpDatasource, error) {
	return service.InstanceManager.Load(iid)
}

// mcpLibrary is a log library the token has access to
type mcpLibrary struct {
	table   dbmodel.BaseTable
	compile querycompile.CompileContext
	op      mcpDatasource
	columns []*view.RespColumn
}

func (m *mcpCall) library(id int) (*mcpLibrary, error) {
	m.request.Tid = id
	denied := mcpErrorf("日志库 %d 不存在或令牌没有权限，请用 list_log_libraries 查看可用的日志库", id)
	allowed, err := querytoken.HasTablePermission(m.tokenID, id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, denied
	}
	compile, table, err := buildRunContext(id)
	if err != nil {
		if table.ID == 0 || table.Database == nil {
			return nil, denied
		}
		return nil, err
	}
	m.table = table
	op, err := loadMCPDatasource(table.Database.Iid)
	if err != nil {
		return nil, err
	}
	columns, err := op.ListColumn(table.Database.Name, table.Name, false)
	if err != nil {
		return nil, err
	}
	return &mcpLibrary{table: table, compile: compile, op: op, columns: columns}, nil
}

func (l *mcpLibrary) column(name string) *view.RespColumn {
	for _, column := range l.columns {
		if column != nil && column.Name == name {
			return column
		}
	}
	return nil
}

func mcpColumnType(typeDesc string) view.QueryValueType {
	for _, wrapper := range []string{"LowCardinality(", "Nullable("} {
		typeDesc = strings.TrimPrefix(typeDesc, wrapper)
	}
	switch {
	case strings.HasPrefix(typeDesc, "Int"), strings.HasPrefix(typeDesc, "UInt"), strings.HasPrefix(typeDesc, "Float"), strings.HasPrefix(typeDesc, "Decimal"):
		return view.QueryValueTypeNumber
	case strings.HasPrefix(typeDesc, "Bool"):
		return view.QueryValueTypeBoolean
	case strings.HasPrefix(typeDesc, "Date"):
		return view.QueryValueTypeDatetime
	}
	return view.QueryValueTypeString
}

// field resolves a name to a real column, or else to a path inside the JSON of the log
func (l *mcpLibrary) field(name string, value interface{}) (view.QueryFieldRef, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return view.QueryFieldRef{}, mcpErrorf("字段名不能为空")
	}
	ref := view.QueryFieldRef{FieldKey: name, Path: name, Source: view.QueryFieldSourceColumn, ValueType: view.QueryValueTypeString}
	if column := l.column(name); column != nil {
		ref.ValueType = mcpColumnType(column.TypeDesc)
		return ref, nil
	}
	if name == mcpRawLogColumn {
		return ref, nil
	}
	if l.compile.RawJSONColumnUnavailable {
		return ref, mcpErrorf("字段 %s 不存在，请用 list_log_libraries 查看该日志库的字段", name)
	}
	ref.Source = view.QueryFieldSourceJSONPath
	if list, ok := value.([]interface{}); ok && len(list) > 0 {
		value = list[0]
	}
	switch value.(type) {
	case json.Number:
		ref.ValueType = view.QueryValueTypeNumber
	case bool:
		ref.ValueType = view.QueryValueTypeBoolean
	}
	return ref, nil
}

func (l *mcpLibrary) condition(filter mcpFilter) (view.QueryConditionV2, error) {
	field, err := l.field(filter.Field, filter.Value)
	if err != nil {
		return view.QueryConditionV2{}, err
	}
	cond := view.QueryConditionV2{Field: field, Operator: view.QueryOperator(filter.Operator), Value: filter.Value}
	values := []interface{}{filter.Value}
	switch cond.Operator {
	case view.QueryOperatorEQ, view.QueryOperatorNEQ, view.QueryOperatorContains, view.QueryOperatorNotContains,
		view.QueryOperatorGT, view.QueryOperatorGTE, view.QueryOperatorLT, view.QueryOperatorLTE:
	case view.QueryOperatorIn:
		list, ok := filter.Value.([]interface{})
		if !ok || len(list) == 0 || len(list) > mcpMaxInValues {
			return cond, mcpErrorf("字段 %s 使用 in 时，value 必须是 1 到 %d 个值的数组", filter.Field, mcpMaxInValues)
		}
		values = list
	default:
		return cond, mcpErrorf("不支持的 operator：%q", filter.Operator)
	}
	for _, value := range values {
		switch value.(type) {
		case string, bool, json.Number:
		default:
			return cond, mcpErrorf("字段 %s 的 value 必须是字符串、数字或布尔值", filter.Field)
		}
	}
	if field.ValueType == view.QueryValueTypeBoolean && (cond.Operator == view.QueryOperatorEQ || cond.Operator == view.QueryOperatorNEQ) {
		text := strings.ToLower(fmt.Sprint(filter.Value))
		if text != "true" && text != "false" {
			return cond, mcpErrorf("字段 %s 是布尔类型，value 只能是 true 或 false", filter.Field)
		}
		cond.Operator, cond.Value = view.QueryOperatorIsFalse, nil
		if (text == "true") == (filter.Operator == "=") {
			cond.Operator = view.QueryOperatorIsTrue
		}
	}
	return cond, nil
}

func mcpMaxHours() int {
	if hours := econf.GetInt("mcp.maxRangeHours"); hours > 0 {
		return hours
	}
	return mcpDefaultMaxHours
}

func mcpParseTime(name string, value mcpText, timeFieldType int) (time.Time, error) {
	t, err := clickhouse.ParseContextAnchor(string(value), timeFieldType)
	if err != nil {
		return t, mcpErrorf("%s 无法识别，请使用 2026-01-02T15:04:05+08:00 这样的格式", name)
	}
	return t, nil
}

func (a mcpQueryArgs) timeRange(now time.Time) (start, end time.Time, err error) {
	maxRange := time.Duration(mcpMaxHours()) * time.Hour
	end = now
	if a.EndTime != "" {
		if end, err = mcpParseTime("end_time", a.EndTime, dbmodel.TimeFieldTypeDT); err != nil {
			return
		}
	}
	if a.StartTime != "" {
		if start, err = mcpParseTime("start_time", a.StartTime, dbmodel.TimeFieldTypeDT); err != nil {
			return
		}
	} else {
		minutes := mcpClamp(a.LastMinutes, mcpDefaultMinutes, int(maxRange/time.Minute)+1)
		start = end.Add(-time.Duration(minutes) * time.Minute)
	}
	if !start.Before(end) {
		return start, end, mcpErrorf("开始时间必须早于结束时间")
	}
	if end.Sub(start) > maxRange {
		return start, end, mcpErrorf("时间范围最长 %d 小时，请缩小后重试", mcpMaxHours())
	}
	return start, end, nil
}

// prepare checks the arguments shared by search_logs and count_logs
func (m *mcpCall) prepare(args mcpQueryArgs) (*mcpLibrary, mcpObject, error) {
	m.request.Tid = args.LibraryID
	if len(args.Filters) > mcpMaxFilters {
		return nil, nil, mcpErrorf("过滤条件最多 %d 个", mcpMaxFilters)
	}
	start, end, err := args.timeRange(time.Now())
	if err != nil {
		return nil, nil, err
	}
	library, err := m.library(args.LibraryID)
	if err != nil {
		return nil, nil, err
	}
	// the end is exclusive in SQL
	m.request.ST, m.request.ET = start.Unix(), end.Unix()+1
	if args.Keyword != "" {
		args.Filters = append([]mcpFilter{{Field: mcpRawLogColumn, Operator: "contains", Value: args.Keyword}}, args.Filters...)
	}
	for _, filter := range args.Filters {
		cond, err := library.condition(filter)
		if err != nil {
			return nil, nil, err
		}
		m.request.Conditions = append(m.request.Conditions, cond)
	}
	if _, _, err = querycompile.Compile(m.request, library.compile); err != nil {
		return nil, nil, mcpErrorf("过滤条件有误：%s", err)
	}
	return library, mcpObject{"start_time": start.Format(time.RFC3339), "end_time": end.Format(time.RFC3339)}, nil
}

func (m *mcpCall) listLibraries(raw json.RawMessage) (interface{}, error) {
	var args struct {
		LibraryID *int `json:"library_id"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	result := mcpObject{"server_time": time.Now().Format(time.RFC3339)}
	if args.LibraryID != nil {
		library, err := m.library(*args.LibraryID)
		if err != nil {
			return nil, err
		}
		fields := make([]mcpObject, 0, len(library.columns))
		for _, column := range library.columns {
			if column != nil && !strings.HasPrefix(column.Name, "_inner_") {
				fields = append(fields, mcpObject{"name": column.Name, "type": column.TypeDesc})
			}
		}
		m.count = uint64(len(fields))
		info := mcpLibraryInfo(library.table)
		info["time_field"] = library.compile.TimeField
		info["fields"] = fields
		result["library"] = info
		return result, nil
	}
	ids, err := querytoken.TableIDs(m.tokenID)
	if err != nil {
		return nil, err
	}
	libraries := make([]mcpObject, 0, len(ids))
	for _, id := range ids {
		table, err := dbmodel.TableInfo(invoker.Db, id)
		if err != nil {
			return nil, err
		}
		if table.ID != 0 && table.Database != nil {
			libraries = append(libraries, mcpLibraryInfo(table))
		}
	}
	m.count = uint64(len(libraries))
	result["libraries"] = libraries
	return result, nil
}

func mcpLibraryInfo(table dbmodel.BaseTable) mcpObject {
	return mcpObject{"id": table.ID, "name": table.Name, "database": table.Database.Name, "description": table.Desc}
}

func (m *mcpCall) searchLogs(raw json.RawMessage) (interface{}, error) {
	var args struct {
		mcpQueryArgs
		Page   int      `json:"page"`
		Fields []string `json:"fields"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	if args.Page > mcpMaxPage {
		return nil, mcpErrorf("最多翻到第 %d 页，请缩小时间范围或增加过滤条件", mcpMaxPage)
	}
	m.request.Page = uint32(mcpClamp(args.Page, 1, mcpMaxPage))
	m.request.PageSize = uint32(mcpClamp(args.Limit, mcpDefaultLogs, mcpMaxLogs))
	library, result, err := m.prepare(args.mcpQueryArgs)
	if err != nil {
		return nil, err
	}
	found, err := runStructuredQueryOnce(m.ctx, library.op, m.request, library.compile)
	if err != nil {
		return nil, err
	}
	m.count = found.Count
	result["total"], result["page"] = found.Count, m.request.Page
	if len(args.Fields) > 0 {
		args.Fields = append(args.Fields, library.compile.TimeField, dbmodel.TimeFieldNanoseconds)
	}
	m.putRows(result, "logs", m.cleanLogs(found.Logs, args.Fields), mcpMaxResultBytes)
	return result, nil
}

func (m *mcpCall) countLogs(raw json.RawMessage) (interface{}, error) {
	var args struct {
		mcpQueryArgs
		GroupBy string `json:"group_by"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	library, result, err := m.prepare(args.mcpQueryArgs)
	if err != nil {
		return nil, err
	}
	if args.GroupBy == "" {
		sql, _, err := querycompile.CompileCount(m.request, library.compile)
		if err != nil {
			return nil, err
		}
		rows, err := runSQL(m.ctx, library.op, sql)
		if err != nil {
			return nil, err
		}
		m.count = extractCount(rows.Logs, 0)
		result["total"] = m.count
		return result, nil
	}
	field, err := library.field(args.GroupBy, nil)
	if err != nil {
		return nil, err
	}
	stats, err := runFieldStatsOnce(m.ctx, library.op, view.QueryFieldStatsRequest{
		QueryRequestV2: m.request, Field: field, Limit: args.Limit,
	}, library.compile)
	if err != nil {
		return nil, err
	}
	m.count = stats.Total
	groups := make([]mcpObject, 0, len(stats.Items))
	for _, item := range stats.Items {
		groups = append(groups, mcpObject{"value": m.clean(args.GroupBy, item.Value), "count": item.Count})
	}
	result["group_by"], result["total_with_value"] = args.GroupBy, stats.Total
	m.putRows(result, "groups", groups, mcpMaxResultBytes)
	return result, nil
}

func (m *mcpCall) logContext(raw json.RawMessage) (interface{}, error) {
	var args struct {
		LibraryID int     `json:"library_id"`
		Time      mcpText `json:"time"`
		Field     string  `json:"field"`
		Value     mcpText `json:"value"`
		Before    int     `json:"before"`
		After     int     `json:"after"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	library, err := m.library(args.LibraryID)
	if err != nil {
		return nil, err
	}
	at, err := mcpParseTime("time", args.Time, library.table.TimeFieldType)
	if err != nil {
		return nil, err
	}
	if args.Field != "" && library.column(args.Field) == nil {
		return nil, mcpErrorf("字段 %s 不在该日志库的字段列表里", args.Field)
	}
	m.request.ST, m.request.ET = at.Unix()-mcpContextWindow, at.Unix()+mcpContextWindow
	logs, err := base.QueryContextLogs(library.op, &library.table, view.ReqLogsContext{
		Anchor: string(args.Time), Field: args.Field, Value: string(args.Value),
		Before: mcpClamp(args.Before, mcpContextLogs, mcpMaxLogs),
		After:  mcpClamp(args.After, mcpContextLogs, mcpMaxLogs),
		Window: mcpContextWindow,
	})
	if err != nil {
		return nil, err
	}
	m.count = uint64(len(logs))
	result := mcpObject{"time": args.Time}
	m.putRows(result, "logs", m.cleanLogs(logs, nil), mcpMaxResultBytes)
	return result, nil
}

func (m *mcpCall) trace(raw json.RawMessage) (interface{}, error) {
	var args struct {
		LibraryID int     `json:"library_id"`
		TraceID   mcpText `json:"trace_id"`
		Time      mcpText `json:"time"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	conf := base.LoadTraceConfig()
	traceID := string(args.TraceID)
	if traceID == "" || len(traceID) > mcpMaxTraceID {
		return nil, mcpErrorf("trace_id 不能为空，且不能超过 %d 个字符", mcpMaxTraceID)
	}
	for _, ignored := range conf.IgnoreValues {
		if traceID == ignored {
			return nil, mcpErrorf("%s 是占位值，不是真实的链路", traceID)
		}
	}
	library, err := m.library(args.LibraryID)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	start, end := at.Add(-time.Duration(mcpMaxHours())*time.Hour), at
	if args.Time != "" {
		if at, err = mcpParseTime("time", args.Time, library.table.TimeFieldType); err != nil {
			return nil, err
		}
		start, end = at.Add(-30*time.Minute), at.Add(30*time.Minute)
	}
	m.request.ST, m.request.ET = start.Unix(), end.Unix()+1
	result := mcpObject{"trace_id": traceID}

	filter := mcpFilter{Field: mcpRawLogColumn, Operator: "contains", Value: traceID}
	for _, name := range conf.Fields {
		if library.column(name) != nil {
			filter.Field, filter.Operator = name, "="
			break
		}
	}
	m.request.PageSize = mcpMaxLogs
	cond, err := library.condition(filter)
	if err != nil {
		return nil, err
	}
	m.request.Conditions = []view.QueryConditionV2{cond}
	found, logsErr := runStructuredQueryOnce(m.ctx, library.op, m.request, library.compile)
	if logsErr != nil {
		elog.Error("mcp trace logs failed", elog.FieldErr(logsErr))
		result["logs_note"] = "日志查询失败，详情见后端日志"
	} else {
		m.count = found.Count
		logs := m.cleanLogs(found.Logs, nil)
		for i, j := 0, len(logs)-1; i < j; i, j = i+1, j-1 {
			logs[i], logs[j] = logs[j], logs[i]
		}
		result["logs_total"] = found.Count
		m.putRows(result, "logs", logs, mcpMaxResultBytes/2)
	}

	oap := base.LoadSkywalkingConfig()
	if !oap.Enabled() {
		result["spans_note"] = "未配置 SkyWalking 查询地址，只返回日志"
	} else if spans, spansErr := skywalking.QueryTrace(m.ctx, oap, traceID, at); spansErr != nil {
		elog.Error("mcp trace spans failed", elog.FieldErr(spansErr))
		result["spans_note"] = "SkyWalking 查询失败，详情见后端日志"
		if logsErr != nil {
			return nil, logsErr
		}
	} else {
		result["spans_total"] = len(spans)
		m.putRows(result, "spans", m.cleanSpans(spans), mcpMaxResultBytes/2)
	}
	return result, nil
}

// clean decodes, redacts and shortens one value
func (m *mcpCall) clean(name string, value interface{}) interface{} {
	raw, err := json.Marshal(value)
	if err != nil {
		// NaN and Inf have no JSON form
		raw, _ = json.Marshal(fmt.Sprint(value))
	}
	var decoded interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&decoded); err != nil {
		return nil
	}
	return mcpShorten(m.redact.Field(name, decoded))
}

func mcpShorten(value interface{}) interface{} {
	switch v := value.(type) {
	case string:
		if runes := []rune(v); len(runes) > mcpMaxTextRunes {
			return string(runes[:mcpMaxTextRunes]) + fmt.Sprintf("…[已截断，共 %d 字]", len(runes))
		}
	case []interface{}:
		for i := range v {
			v[i] = mcpShorten(v[i])
		}
	case map[string]interface{}:
		for key := range v {
			v[key] = mcpShorten(v[key])
		}
	}
	return value
}

func (m *mcpCall) cleanLogs(logs []map[string]interface{}, fields []string) []mcpObject {
	wanted := make(map[string]bool, len(fields))
	for _, field := range fields {
		wanted[field] = true
	}
	res := make([]mcpObject, 0, len(logs))
	for _, log := range logs {
		row := mcpObject{}
		for name, value := range log {
			if value == nil || value == "" || value == "[NULL]" || strings.HasPrefix(name, "_inner_") || (len(wanted) > 0 && !wanted[name]) {
				continue
			}
			row[name] = m.clean(name, value)
		}
		res = append(res, row)
	}
	return res
}

func (m *mcpCall) cleanSpans(spans []view.TraceSpan) []mcpObject {
	// failed steps are kept when there are too many
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].IsError != spans[j].IsError {
			return spans[i].IsError
		}
		return spans[i].StartTime < spans[j].StartTime
	})
	if len(spans) > mcpMaxSpans {
		spans = spans[:mcpMaxSpans]
	}
	res := make([]mcpObject, 0, len(spans))
	for _, span := range spans {
		row := mcpObject{
			"id":          fmt.Sprintf("%s:%d", span.SegmentId, span.SpanId),
			"service":     span.ServiceCode,
			"endpoint":    m.clean("", span.EndpointName),
			"type":        span.Type,
			"start_time":  time.UnixMilli(span.StartTime).Format("2006-01-02T15:04:05.000Z07:00"),
			"duration_ms": span.EndTime - span.StartTime,
			"error":       span.IsError,
		}
		if span.ParentSpanId >= 0 {
			row["parent"] = fmt.Sprintf("%s:%d", span.SegmentId, span.ParentSpanId)
		} else if len(span.Refs) > 0 {
			row["parent"] = fmt.Sprintf("%s:%d", span.Refs[0].ParentSegmentId, span.Refs[0].ParentSpanId)
		}
		for name, value := range map[string]string{"peer": span.Peer, "component": span.Component} {
			if value != "" {
				row[name] = m.clean("", value)
			}
		}
		if tags := m.cleanPairs(span.Tags); len(tags) > 0 {
			row["tags"] = tags
		}
		events := make([]mcpObject, 0, len(span.Logs))
		for _, item := range span.Logs {
			events = append(events, m.cleanPairs(item.Data))
		}
		if len(events) > 0 {
			row["events"] = events
		}
		res = append(res, row)
	}
	return res
}

func (m *mcpCall) cleanPairs(pairs []view.TraceKeyValue) mcpObject {
	res := mcpObject{}
	for _, pair := range pairs {
		if pair.Value != "" {
			res[pair.Key] = m.clean(pair.Key, pair.Value)
		}
	}
	return res
}

// putRows adds as many rows as fit, so one call can not flood the context of the model
func (m *mcpCall) putRows(result mcpObject, name string, rows []mcpObject, maxBytes int) {
	kept := make([]mcpObject, 0, len(rows))
	size := 0
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			continue
		}
		if size += len(raw); size > maxBytes && len(kept) > 0 {
			result[name+"_omitted"] = len(rows) - len(kept)
			result[name+"_omitted_note"] = "内容过长，其余未返回。可缩小范围、减小 limit 或用 fields 指定字段"
			break
		}
		kept = append(kept, row)
	}
	result[name] = kept
}
