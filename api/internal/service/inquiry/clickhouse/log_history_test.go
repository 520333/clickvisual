package clickhouse

import (
	"strings"
	"testing"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func TestHistorySQL(t *testing.T) {
	param := view.ReqQuery{Database: "d", Table: "t", TimeField: "_time_second_", TimeFieldType: db.TimeFieldTypeDT}
	req := view.ReqLogHistory{At: time.Unix(1000000, 5), Span: 7 * 24 * time.Hour, Column: "_raw_log_", Contains: []string{`50% a_b'\`}}
	h := newLogHistory(req, time.Unix(1000100, 0))
	if h.At != 1000001 || h.End != 1000101 || h.Start != 1000001-7*86400 || !h.HasYesterday {
		t.Fatalf("h = %+v", h)
	}
	sql := buildHistorySQL(param, req, h)
	for _, want := range []string{
		"toUnixTimestamp(min(`_time_second_`)) AS first_at",
		"countIf(`_time_second_` >= toDateTime(996401) AND `_time_second_` < toDateTime(1000001)) AS last_hour",
		"countIf(`_time_second_` >= toDateTime(910001) AND `_time_second_` < toDateTime(913601)) AS yesterday",
		"FROM `d`.`t` WHERE `_time_second_` >= toDateTime(395201) AND `_time_second_` < toDateTime(1000101)",
		"`_raw_log_` LIKE '%50\\\\% a\\\\_b\\'\\\\\\\\%'",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("missing %s in\n%s", want, sql)
		}
	}
	group := buildHistoryGroupSQL(param, req, h, "_pod_name_")
	if !strings.Contains(group, "toString(`_pod_name_`) AS cv_value") || !strings.Contains(group, "toDateTime(913601)") {
		t.Errorf("group = %s", group)
	}
	param.TimeFieldType = db.TimeFieldTypeTsMs
	if sql = buildHistorySQL(param, req, h); !strings.Contains(sql, "intDiv(min(`_time_second_`), 1000)") || !strings.Contains(sql, ">= 395201000") {
		t.Errorf("ms = %s", sql)
	}
	// a log older than an hour has a full hour after it
	if h = newLogHistory(req, time.Unix(2000000, 0)); h.End != h.At+3600 {
		t.Errorf("end = %d", h.End)
	}
}
