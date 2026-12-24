package clickhouse

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func TestParseContextAnchor(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	want := time.Date(2026, 12, 16, 15, 20, 30, 123000000, shanghai)

	cases := []struct {
		name      string
		anchor    string
		fieldType int
		want      time.Time
	}{
		{"rfc3339 nano from DateTime64 json", "2026-12-16T15:20:30.123+08:00", db.TimeFieldTypeDT3, want},
		{"rfc3339 with nanoseconds", "2026-12-16T15:20:30.123456789+08:00", db.TimeFieldTypeDT9,
			time.Date(2026, 12, 16, 15, 20, 30, 123456789, shanghai)},
		{"space layout with zone", "2026-12-16 15:20:30.123+08:00", db.TimeFieldTypeDT3, want},
		{"unix seconds", "1797405630", db.TimeFieldTypeSecond, time.Unix(1797405630, 0)},
		{"unix seconds with fraction", "1797405630.5", db.TimeFieldTypeDT, time.Unix(1797405630, 500000000)},
		{"unix ms by field type", "1797405630123", db.TimeFieldTypeTsMs, time.UnixMilli(1797405630123)},
		{"unix ms by magnitude", "1797405630123", db.TimeFieldTypeDT9, time.UnixMilli(1797405630123)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseContextAnchor(tc.anchor, tc.fieldType)
			require.NoError(t, err)
			assert.True(t, tc.want.Equal(got), "want %s, got %s", tc.want, got)
		})
	}

	_, err := parseContextAnchor("", db.TimeFieldTypeDT3)
	assert.Error(t, err)
	_, err = parseContextAnchor("not-a-time", db.TimeFieldTypeDT3)
	assert.Error(t, err)
}

func TestBuildContextSQL(t *testing.T) {
	anchor := time.Unix(1797405630, 123000000)
	window := time.Hour

	before := buildContextSQL("*", "`ttcloud`.`app_dev`", "_collect_time_", db.TimeFieldTypeDT3,
		anchor, window, "`hostname` = 'pod-a'", 50, true)
	assert.Equal(t,
		"SELECT * FROM `ttcloud`.`app_dev` WHERE "+
			"_collect_time_ <= fromUnixTimestamp64Nano(toInt64(1797405630123000000)) AND "+
			"_collect_time_ >= fromUnixTimestamp64Nano(toInt64(1797402030123000000)) AND "+
			"(`hostname` = 'pod-a') ORDER BY _collect_time_ DESC LIMIT 50",
		before)

	after := buildContextSQL("*", "`ttcloud`.`app_dev`", "_collect_time_", db.TimeFieldTypeDT3,
		anchor, window, "", 20, false)
	assert.Equal(t,
		"SELECT * FROM `ttcloud`.`app_dev` WHERE "+
			"_collect_time_ > fromUnixTimestamp64Nano(toInt64(1797405630123000000)) AND "+
			"_collect_time_ <= fromUnixTimestamp64Nano(toInt64(1797409230123000000)) "+
			"ORDER BY _collect_time_ ASC LIMIT 20",
		after)
}

func TestContextTimeLiteral(t *testing.T) {
	ts := time.Unix(1797405630, 123000000)
	assert.Equal(t, "toDateTime(1797405630)", contextTimeLiteral(db.TimeFieldTypeDT, ts))
	assert.Equal(t, "1797405630", contextTimeLiteral(db.TimeFieldTypeSecond, ts))
	assert.Equal(t, "1797405630123", contextTimeLiteral(db.TimeFieldTypeTsMs, ts))
	assert.Equal(t, "fromUnixTimestamp64Nano(toInt64(1797405630123000000))", contextTimeLiteral(db.TimeFieldTypeDT6, ts))
}

func TestEscapeContextValue(t *testing.T) {
	assert.Equal(t, `pod-a`, escapeContextValue("pod-a"))
	assert.Equal(t, `a\' OR 1=1 --`, escapeContextValue("a' OR 1=1 --"))
	assert.Equal(t, `a\\\'b`, escapeContextValue(`a\'b`))
}

func TestContextFieldPattern(t *testing.T) {
	for _, ok := range []string{"hostname", "_pod_name_", "container_name", "host_ip2"} {
		assert.True(t, contextFieldPattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "1abc", "host name", "a`b", "a;drop", "rawLog.field", "x='1'"} {
		assert.False(t, contextFieldPattern.MatchString(bad), bad)
	}
}

func TestReqLogsContextNormalize(t *testing.T) {
	r := view.ReqLogsContext{}
	r.Normalize()
	assert.Equal(t, view.LogsContextDefaultSize, r.Before)
	assert.Equal(t, view.LogsContextDefaultSize, r.After)
	assert.Equal(t, int64(view.LogsContextDefaultWindow), r.Window)

	r = view.ReqLogsContext{Before: 10000, After: -1, Window: 10 * 86400}
	r.Normalize()
	assert.Equal(t, view.LogsContextMaxSize, r.Before)
	assert.Equal(t, view.LogsContextDefaultSize, r.After)
	assert.Equal(t, int64(view.LogsContextMaxWindow), r.Window)
}
