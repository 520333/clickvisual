package clickhouse

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/spf13/cast"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	historyAfter  = time.Hour
	historyGroups = 5
)

// LogHistory 统计某条日志之前 span 时间内（以及之后 1 小时内）同类日志的数量。
// param 需要已填好 Database / Table / TimeField / TimeFieldType。只做一次，不重试，超时由 ctx 控制。
func (c *ClickHouseX) LogHistory(ctx context.Context, param view.ReqQuery, req view.ReqLogHistory) (*view.LogHistory, error) {
	if len(req.Contains) == 0 {
		return nil, errors.New("nothing to compare")
	}
	for _, column := range append([]string{req.Column}, req.GroupBy...) {
		if err := c.checkContextField(param.Database, param.Table, column); err != nil {
			return nil, err
		}
	}
	res := newLogHistory(req, time.Now())
	rows, err := c.doQueryContext(ctx, buildHistorySQL(param, req, res), false)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || cast.ToUint64(rows[0]["total"]) == 0 {
		return nil, nil
	}
	row := rows[0]
	res.Total, res.First, res.Last = cast.ToUint64(row["total"]), cast.ToInt64(row["first_at"]), cast.ToInt64(row["last_at"])
	res.LastHour, res.LastDay = cast.ToUint64(row["last_hour"]), cast.ToUint64(row["last_day"])
	res.Yesterday, res.After = cast.ToUint64(row["yesterday"]), cast.ToUint64(row["after_count"])
	for _, column := range req.GroupBy {
		// 分布只是补充信息，查不出来就不展示
		rows, err = c.doQueryContext(ctx, buildHistoryGroupSQL(param, req, res, column), false)
		if err != nil {
			break
		}
		group := view.LogHistoryGroup{Field: column}
		for _, item := range rows {
			if value := cast.ToString(item["cv_value"]); value != "" {
				group.Items = append(group.Items, view.LogHistoryItem{Value: value, Count: cast.ToUint64(item["cv_count"])})
			}
		}
		if len(group.Items) > 0 {
			res.Groups = append(res.Groups, group)
		}
	}
	return res, nil
}

// newLogHistory 时间都按秒取整，区间为左闭右开；split 是所选日志的下一秒
func newLogHistory(req view.ReqLogHistory, now time.Time) *view.LogHistory {
	split := req.At.Truncate(time.Second).Add(time.Second)
	end := split.Add(historyAfter)
	if end.After(now) {
		end = now.Truncate(time.Second).Add(time.Second)
	}
	if end.Before(split) {
		end = split
	}
	return &view.LogHistory{
		Contains: req.Contains, At: split.Unix(), Start: split.Add(-req.Span).Unix(), End: end.Unix(),
		HasYesterday: req.Span >= 25*time.Hour, Groups: []view.LogHistoryGroup{},
	}
}

func buildHistorySQL(param view.ReqQuery, req view.ReqLogHistory, h *view.LogHistory) string {
	between := func(from, to int64) string { return "countIf(" + historyRange(param, from, to) + ")" }
	at, hour, day := h.At, int64(3600), int64(86400)
	return fmt.Sprintf("SELECT count() AS total, %s AS first_at, %s AS last_at, %s AS last_hour, %s AS last_day, %s AS yesterday, %s AS after_count FROM `%s`.`%s` WHERE %s",
		historyUnix(param, "min"), historyUnix(param, "max"),
		between(at-hour, at), between(at-day, at), between(at-day-hour, at-day), between(at, h.End),
		param.Database, param.Table, historyWhere(param, req, h.Start, h.End))
}

func buildHistoryGroupSQL(param view.ReqQuery, req view.ReqLogHistory, h *view.LogHistory, column string) string {
	return fmt.Sprintf("SELECT toString(`%s`) AS cv_value, count() AS cv_count FROM `%s`.`%s` WHERE %s GROUP BY cv_value ORDER BY cv_count DESC LIMIT %d",
		column, param.Database, param.Table, historyWhere(param, req, h.At-86400, h.End), historyGroups)
}

func historyWhere(param view.ReqQuery, req view.ReqLogHistory, from, to int64) string {
	parts := []string{historyRange(param, from, to)}
	for _, text := range req.Contains {
		// LIKE 可以用上原始日志的 tokenbf 索引
		pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
		parts = append(parts, fmt.Sprintf("`%s` LIKE '%%%s%%'", req.Column, escapeContextValue(pattern)))
	}
	return strings.Join(parts, " AND ")
}

func historyRange(param view.ReqQuery, from, to int64) string {
	return fmt.Sprintf("`%s` >= %s AND `%s` < %s",
		param.TimeField, contextTimeLiteral(param.TimeFieldType, time.Unix(from, 0)),
		param.TimeField, contextTimeLiteral(param.TimeFieldType, time.Unix(to, 0)))
}

func historyUnix(param view.ReqQuery, fn string) string {
	expr := fn + "(`" + param.TimeField + "`)"
	switch param.TimeFieldType {
	case db.TimeFieldTypeTsMs:
		return "intDiv(" + expr + ", " + strconv.Itoa(1000) + ")"
	case db.TimeFieldTypeSecond:
		return expr
	}
	return "toUnixTimestamp(" + expr + ")"
}
