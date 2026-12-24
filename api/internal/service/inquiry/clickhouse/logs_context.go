package clickhouse

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ego-component/egorm"
	"github.com/pkg/errors"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/inquiry/factory"
)

var contextFieldPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// contextAnchorLayouts 定位时间支持的字符串格式。
// 日志里的 DateTime/DateTime64 字段经 JSON 序列化后是 RFC3339，手工传参时常用空格分隔格式。
var contextAnchorLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
}

// GetLogsContext 以 anchor 时间为中心，查询前 before 行（含 anchor 本身）和后 after 行日志。
// param 需要已填好 Tid / Database / Table / TimeField / TimeFieldType。
func (c *ClickHouseX) GetLogsContext(param view.ReqQuery, tid int, req view.ReqLogsContext) (res view.RespLogsContext, err error) {
	st := time.Now()
	req.Normalize()
	res.Before = make([]map[string]interface{}, 0)
	res.After = make([]map[string]interface{}, 0)
	res.Field, res.Value, res.Window = req.Field, req.Value, req.Window

	orderField, orderFieldType := contextOrderField(param, tid)
	anchor, err := parseContextAnchor(req.Anchor, orderFieldType)
	if err != nil {
		return res, err
	}

	extraWhere := ""
	if req.Field != "" {
		if err = c.checkContextField(param.Database, param.Table, req.Field); err != nil {
			return res, err
		}
		extraWhere = fmt.Sprintf("`%s` = '%s'", req.Field, escapeContextValue(req.Value))
	}

	table := param.DatabaseTable
	if table == "" {
		table = fmt.Sprintf("`%s`.`%s`", param.Database, param.Table)
	}
	window := time.Duration(req.Window) * time.Second
	selectFields := genSelectFields(tid)
	res.BeforeSQL = buildContextSQL(selectFields, table, orderField, orderFieldType, anchor, window, extraWhere, req.Before, true)
	res.AfterSQL = buildContextSQL(selectFields, table, orderField, orderFieldType, anchor, window, extraWhere, req.After, false)

	if res.Before, err = c.doQueryWithRetry(res.BeforeSQL, false); err != nil {
		return res, errors.Wrap(err, "query logs before anchor")
	}
	if res.After, err = c.doQueryWithRetry(res.AfterSQL, false); err != nil {
		return res, errors.Wrap(err, "query logs after anchor")
	}
	// before 查询是倒序取的，翻转成升序，方便前端直接拼成 before + after 一条时间线
	for i, j := 0, len(res.Before)-1; i < j; i, j = i+1, j-1 {
		res.Before[i], res.Before[j] = res.Before[j], res.Before[i]
	}

	keys := sortedIndexList(tid)
	for _, logs := range [][]map[string]interface{}{res.Before, res.After} {
		fillLogTimeFields(param, logs)
		factory.RemoveEmptyValues(logs)
		removeHashFields(keys, logs)
	}
	res.Cost = time.Since(st).Milliseconds()
	return res, nil
}

// contextOrderField 与 logsSQL 保持一致：有解析视图（ClickVisual 自建表）时按纳秒字段排序
func contextOrderField(param view.ReqQuery, tid int) (string, int) {
	views, _ := db.ViewList(invoker.Db, egorm.Conds{"tid": tid})
	if len(views) > 0 {
		return db.TimeFieldNanoseconds, db.TimeFieldTypeDT9
	}
	return param.TimeField, param.TimeFieldType
}

func (c *ClickHouseX) checkContextField(database, table, field string) error {
	if !contextFieldPattern.MatchString(field) {
		return errors.Errorf("invalid context field: %s", field)
	}
	columns, err := c.ListColumn(database, table, false)
	if err != nil {
		return errors.Wrap(err, "list columns")
	}
	for _, col := range columns {
		if col.Name == field {
			return nil
		}
	}
	return errors.Errorf("field %s does not exist in %s.%s", field, database, table)
}

// ParseContextAnchor 供其他包解析日志时间，规则见 parseContextAnchor
func ParseContextAnchor(anchor string, timeFieldType int) (time.Time, error) {
	return parseContextAnchor(anchor, timeFieldType)
}

// parseContextAnchor 把前端传来的时间值解析成 time.Time。
// 数字：TsMs 类型或数值大于 1e11 时按毫秒，否则按秒。
func parseContextAnchor(anchor string, timeFieldType int) (time.Time, error) {
	anchor = strings.TrimSpace(anchor)
	if anchor == "" {
		return time.Time{}, errors.New("anchor is required")
	}
	if num, err := strconv.ParseFloat(anchor, 64); err == nil {
		if timeFieldType == db.TimeFieldTypeTsMs || num > 1e11 {
			ms := int64(num)
			return time.UnixMilli(ms), nil
		}
		sec := int64(num)
		nsec := int64((num - float64(sec)) * 1e9)
		return time.Unix(sec, nsec), nil
	}
	for _, layout := range contextAnchorLayouts {
		if t, err := time.ParseInLocation(layout, anchor, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.Errorf("invalid anchor time: %s", anchor)
}

// contextTimeLiteral 生成与时间字段类型可比较的 ClickHouse 字面量
func contextTimeLiteral(fieldType int, t time.Time) string {
	switch fieldType {
	case db.TimeFieldTypeDT3, db.TimeFieldTypeDT6, db.TimeFieldTypeDT9:
		return fmt.Sprintf("fromUnixTimestamp64Nano(toInt64(%d))", t.UnixNano())
	case db.TimeFieldTypeDT:
		return fmt.Sprintf("toDateTime(%d)", t.Unix())
	case db.TimeFieldTypeTsMs:
		return strconv.FormatInt(t.UnixMilli(), 10)
	}
	// TimeFieldTypeSecond 及其他：unix 秒
	return strconv.FormatInt(t.Unix(), 10)
}

// buildContextSQL 生成单侧上下文查询。
// before=true：anchor-window <= t <= anchor，倒序取 limit 行（包含 anchor 本身及同一时刻的日志）；
// before=false：anchor < t <= anchor+window，升序取 limit 行。
func buildContextSQL(selectFields, table, orderField string, orderFieldType int, anchor time.Time, window time.Duration, extraWhere string, limit int, before bool) string {
	anchorLit := contextTimeLiteral(orderFieldType, anchor)
	var cond, order string
	if before {
		cond = fmt.Sprintf("%s <= %s AND %s >= %s", orderField, anchorLit, orderField, contextTimeLiteral(orderFieldType, anchor.Add(-window)))
		order = "DESC"
	} else {
		cond = fmt.Sprintf("%s > %s AND %s <= %s", orderField, anchorLit, orderField, contextTimeLiteral(orderFieldType, anchor.Add(window)))
		order = "ASC"
	}
	if extraWhere != "" {
		cond = fmt.Sprintf("%s AND (%s)", cond, extraWhere)
	}
	return fmt.Sprintf("SELECT %s FROM %s WHERE %s ORDER BY %s %s LIMIT %d", selectFields, table, cond, orderField, order, limit)
}

func escapeContextValue(v string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v)
}

// fillLogTimeFields 为每行日志补齐前端展示用的 _time_second_ / _time_nanosecond_
func fillLogTimeFields(param view.ReqQuery, logs []map[string]interface{}) {
	for k := range logs {
		if param.TimeField != db.TimeFieldSecond {
			if param.TimeFieldType == db.TimeFieldTypeTsMs {
				if _, ok := logs[k][db.TimeFieldSecond]; !ok {
					logs[k][db.TimeFieldSecond] = logs[k][param.TimeField].(int64) / 1000
					logs[k][db.TimeFieldNanoseconds] = logs[k][param.TimeField].(int64)
				}
			} else if param.TimeFieldType == db.TimeFieldTypeDT3 ||
				param.TimeFieldType == db.TimeFieldTypeDT6 ||
				param.TimeFieldType == db.TimeFieldTypeDT9 {
				logs[k][db.TimeFieldNanoseconds] = logs[k][param.TimeField]
			} else {
				logs[k][db.TimeFieldSecond] = logs[k][param.TimeField]
			}
		} else {
			// If Kafka's key is empty, it will not be displayed on the interface
			if val, ok := logs[k]["_key"]; ok && val == "" {
				delete(logs[k], "_key")
			}
		}
	}
}

// sortedIndexList 读取分析字段，按字段名排序
func sortedIndexList(tid int) []*db.BaseIndex {
	keys, _ := db.IndexList(egorm.Conds{"tid": tid})
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].Field < keys[j].Field
	})
	return keys
}

// removeHashFields 删除 hash 辅助列，不展示给前端
func removeHashFields(keys []*db.BaseIndex, logs []map[string]interface{}) {
	hashKeys := make([]string, 0)
	for _, k := range keys {
		if hashKey, ok := k.GetHashFieldName(); ok {
			hashKeys = append(hashKeys, hashKey)
		}
	}
	if len(hashKeys) == 0 {
		return
	}
	for k := range logs {
		for _, hashKey := range hashKeys {
			delete(logs[k], hashKey)
		}
	}
}
