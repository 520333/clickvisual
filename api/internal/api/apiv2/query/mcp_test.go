package query

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/gotomicro/ego/core/econf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/mcp"
	"github.com/clickvisual/clickvisual/api/internal/service/querytoken"
)

type fakeDatasource struct {
	sqls    []string
	rows    []map[string]interface{}
	context view.ReqLogsContext
	err     error
}

func (f *fakeDatasource) ListColumn(string, string, bool) ([]*view.RespColumn, error) {
	return []*view.RespColumn{
		{Name: "_time_second_", TypeDesc: "DateTime"}, {Name: "_raw_log_", TypeDesc: "String"},
		{Name: "level", TypeDesc: "LowCardinality(Nullable(String))"}, {Name: "cost", TypeDesc: "Nullable(Float64)"},
		{Name: "ok", TypeDesc: "Bool"}, {Name: "trace_id", TypeDesc: "String"}, {Name: "_inner_siphash_level_", TypeDesc: "UInt64"},
	}, nil
}

func (f *fakeDatasource) DoSQL(sql string) (view.RespComplete, error) {
	f.sqls = append(f.sqls, sql)
	if f.err != nil {
		return view.RespComplete{}, f.err
	}
	if strings.Contains(sql, "GROUP BY") {
		return view.RespComplete{Logs: []map[string]interface{}{{"field_value": "13800138000", "count": uint64(3)}}}, nil
	}
	if strings.HasPrefix(sql, "SELECT count()") {
		return view.RespComplete{Logs: []map[string]interface{}{{"count": uint64(42)}}}, nil
	}
	return view.RespComplete{Logs: f.rows}, nil
}

func (f *fakeDatasource) GetLogsContext(_ view.ReqQuery, _ int, req view.ReqLogsContext) (view.RespLogsContext, error) {
	f.context = req
	return view.RespLogsContext{Before: []map[string]interface{}{{"msg": "one"}}, After: []map[string]interface{}{{"msg": "two"}}}, nil
}

type mcpFixture struct {
	t      *testing.T
	source *fakeDatasource
	token  string
	engine *gin.Engine
}

func newMCPFixture(t *testing.T) *mcpFixture {
	econf.Reset()
	d, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, d.AutoMigrate(&dbmodel.BaseDatabase{}, &dbmodel.BaseTable{}, &dbmodel.BaseIndex{}))
	oldDB, oldLoad, oldLimiter := invoker.Db, loadMCPDatasource, mcpLimiter
	invoker.Db = d
	querytoken.SetDBForTest(d)
	f := &mcpFixture{t: t, source: &fakeDatasource{}}
	loadMCPDatasource = func(int) (mcpDatasource, error) { return f.source, nil }
	mcpLimiter = mcp.NewLimiter(1000, time.Minute)
	t.Cleanup(func() {
		invoker.Db, loadMCPDatasource, mcpLimiter = oldDB, oldLoad, oldLimiter
		querytoken.SetDBForTest(nil)
		econf.Reset()
	})
	database := dbmodel.BaseDatabase{Iid: 1, Name: "prod"}
	require.NoError(t, d.Create(&database).Error)
	for _, name := range []string{"app", "secret_app"} {
		require.NoError(t, d.Create(&dbmodel.BaseTable{Did: database.ID, Name: name}).Error)
	}
	created, err := querytoken.Create(view.ReqQueryTokenCreate{Name: "dev", TableIDs: []int{1}}, 1)
	require.NoError(t, err)
	f.token = created.Token
	gin.SetMode(gin.TestMode)
	f.engine = gin.New()
	f.engine.POST("/api/mcp", core.Handle(MCP))
	return f
}

func (f *mcpFixture) post(body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://log.example.com/api/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.token)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	return w
}

func (f *mcpFixture) call(tool, arguments string) (string, bool) {
	f.t.Helper()
	f.source.sqls = nil
	w := f.post(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, arguments), nil)
	require.Equal(f.t, 200, w.Code, w.Body.String())
	var res struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), &res))
	require.Len(f.t, res.Result.Content, 1, w.Body.String())
	return res.Result.Content[0].Text, res.Result.IsError
}

func TestMCPAuthentication(t *testing.T) {
	f := newMCPFixture(t)
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	assert.Equal(t, 200, f.post(list, nil).Code)
	assert.Equal(t, 200, f.post(list, map[string]string{"Origin": "http://log.example.com"}).Code)
	for _, origin := range []string{"https://evil.example.com", "null"} {
		assert.Equal(t, 403, f.post(list, map[string]string{"Origin": origin}).Code)
	}
	assert.Equal(t, 413, f.post(strings.Repeat(" ", mcpMaxBodySize+1), nil).Code)
	assert.Equal(t, 202, f.post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil).Code)
	f.token = "cvqt_wrong"
	assert.Equal(t, 401, f.post(list, nil).Code)
}

func TestMCPOnlyGrantedLibraries(t *testing.T) {
	f := newMCPFixture(t)
	text, isError := f.call("list_log_libraries", `{}`)
	assert.False(t, isError)
	assert.Contains(t, text, `"name":"app"`)
	assert.NotContains(t, text, "secret_app")

	text, isError = f.call("list_log_libraries", `{"library_id":1}`)
	assert.False(t, isError)
	assert.Contains(t, text, `"name":"level"`)
	assert.NotContains(t, text, "_inner_")

	for tool, arguments := range map[string]string{
		"list_log_libraries": `{"library_id":%d}`, "search_logs": `{"library_id":%d}`, "count_logs": `{"library_id":%d}`,
		"get_log_context": `{"library_id":%d,"time":"2026-01-01T00:00:00Z"}`, "get_trace": `{"library_id":%d,"trace_id":"abc"}`,
	} {
		for _, id := range []int{2, 99, 0, -1} {
			text, isError = f.call(tool, fmt.Sprintf(arguments, id))
			assert.True(t, isError, tool)
			assert.Contains(t, text, "没有权限", tool)
			assert.Empty(t, f.source.sqls, tool)
		}
	}
}

func TestMCPSearchLogs(t *testing.T) {
	f := newMCPFixture(t)
	f.source.rows = []map[string]interface{}{{
		"_raw_log_": `{"msg":"login 13800138000","password":"hunter2"}`, "token": "abcdef", "level": "error", "bad": math.NaN(),
		"empty": "", "none": "[NULL]", "_inner_siphash_level_": 1, "attrs": map[string]string{"api_key": "k123", "app": "web"},
		"long": strings.Repeat("长", mcpMaxTextRunes+5),
	}}
	text, isError := f.call("search_logs", `{"library_id":1,"start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-01T01:00:00Z","keyword":"it's",
		"filters":[{"field":"level","operator":"=","value":"error"},{"field":"cost","operator":">","value":1.5},{"field":"ok","operator":"!=","value":true},
		{"field":"user.id","operator":"in","value":[1,2]},{"field":"user.name","operator":"contains","value":"a"}],"limit":999,"page":2}`)
	require.False(t, isError, text)
	require.NotEmpty(t, f.source.sqls)
	sql := f.source.sqls[0]
	for _, part := range []string{
		"FROM `prod`.`app` WHERE _time_second_ >= toDateTime(1767225600) AND _time_second_ < toDateTime(1767229201)",
		`_raw_log_ LIKE '%it\'s%'`, "`level` = 'error'", "`cost` > 1.5", "`ok` = false",
		"JSONExtractFloat(JSONExtractRaw(_raw_log_, 'user'), 'id') IN (1, 2)", "LIMIT 100 OFFSET 100",
	} {
		assert.Contains(t, sql, part)
	}
	for _, secret := range []string{"13800138000", "hunter2", "abcdef", "k123", "_inner_", "none"} {
		assert.NotContains(t, text, secret)
	}
	assert.Contains(t, text, `"total":42`)
	assert.Contains(t, text, `"app":"web"`)
	assert.Contains(t, text, "已截断")
	assert.True(t, json.Valid([]byte(text)))

	text, _ = f.call("search_logs", `{"library_id":1,"fields":["level"]}`)
	assert.Contains(t, text, `"logs":[{"level":"error"}]`)

	var audit dbmodel.QueryTokenAudit
	require.NoError(t, invoker.Db.Order("id asc").First(&audit).Error)
	assert.Equal(t, 1, audit.Tid)
	assert.Equal(t, "app", audit.TableNameRef)
	assert.EqualValues(t, 42, audit.ResultCount)
	assert.Contains(t, audit.QueryJSON, `"mcpTool":"search_logs"`)
}

func TestMCPLimitsResultSize(t *testing.T) {
	f := newMCPFixture(t)
	for i := 0; i < 100; i++ {
		f.source.rows = append(f.source.rows, map[string]interface{}{"msg": strings.Repeat("x", 1500)})
	}
	text, isError := f.call("search_logs", `{"library_id":1,"limit":100}`)
	assert.False(t, isError)
	assert.Less(t, len(text), mcpMaxResultBytes+1024)
	assert.Contains(t, text, "logs_omitted")
}

func TestMCPRejectsBadArguments(t *testing.T) {
	f := newMCPFixture(t)
	for _, arguments := range []string{
		`{"library_id":1,"sql":"select 1"}`,
		`{"library_id":"x"}`,
		`{"library_id":1,"start_time":"yesterday"}`,
		`{"library_id":1,"start_time":"2026-01-02T00:00:00Z","end_time":"2026-01-01T00:00:00Z"}`,
		`{"library_id":1,"start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-03T00:00:00Z"}`,
		`{"library_id":1,"last_minutes":999999}`,
		`{"library_id":1,"page":101}`,
		`{"library_id":1,"filters":[{"field":"cost","operator":"=","value":"1 OR 1=1"}]}`,
		`{"library_id":1,"filters":[{"field":"cost","operator":"contains","value":"1"}]}`,
		`{"library_id":1,"filters":[{"field":"ok","operator":"=","value":"maybe"}]}`,
		`{"library_id":1,"filters":[{"field":"level","operator":"; DROP","value":"1"}]}`,
		`{"library_id":1,"filters":[{"field":"level","operator":"in","value":[]}]}`,
		`{"library_id":1,"filters":[{"field":"level","operator":"=","value":{"a":1}}]}`,
		`{"library_id":1,"filters":[{"field":"","operator":"=","value":"1"}]}`,
	} {
		text, isError := f.call("search_logs", arguments)
		assert.True(t, isError, arguments)
		assert.NotContains(t, text, "详情见后端日志", arguments)
		assert.Empty(t, f.source.sqls, arguments)
	}
}

func TestMCPCountLogs(t *testing.T) {
	f := newMCPFixture(t)
	text, isError := f.call("count_logs", `{"library_id":1}`)
	assert.False(t, isError)
	assert.Contains(t, text, `"total":42`)
	text, isError = f.call("count_logs", `{"library_id":1,"group_by":"level","limit":99}`)
	assert.False(t, isError)
	assert.Contains(t, text, `"count":3`)
	assert.NotContains(t, text, "13800138000")
	assert.Contains(t, f.source.sqls[1], "LIMIT 50")
}

func TestMCPLogContextAndTrace(t *testing.T) {
	f := newMCPFixture(t)
	text, isError := f.call("get_log_context", `{"library_id":1,"time":1767225600,"field":"level","value":"error","before":500}`)
	assert.False(t, isError, text)
	assert.Contains(t, text, `[{"msg":"one"},{"msg":"two"}]`)
	assert.Equal(t, "1767225600", f.source.context.Anchor)
	assert.Equal(t, 100, f.source.context.Before)
	_, isError = f.call("get_log_context", `{"library_id":1,"time":"2026-01-01T00:00:00Z","field":"nope"}`)
	assert.True(t, isError)

	oap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"trace":{"spans":[{"segmentId":"s1","spanId":0,"parentSpanId":-1,"serviceCode":"order","endpointName":"/pay","startTime":1767225600000,"endTime":1767225600250,"isError":true,
			"tags":[{"key":"db.password","value":"p@ss"},{"key":"http.status_code","value":"500"}],"logs":[{"time":1,"data":[{"key":"message","value":"boom"}]}]}]}}}`))
	}))
	defer oap.Close()
	econf.Set("trace.skywalkingOapUrl", oap.URL)
	f.source.rows = []map[string]interface{}{{"msg": "new"}, {"msg": "old"}}
	text, isError = f.call("get_trace", `{"library_id":1,"trace_id":"abc'","time":"2026-01-01T00:00:00Z"}`)
	assert.False(t, isError, text)
	assert.Contains(t, f.source.sqls[0], "`trace_id` = 'abc\\''")
	assert.Contains(t, text, `[{"msg":"old"},{"msg":"new"}]`)
	assert.Contains(t, text, `"duration_ms":250`)
	assert.Contains(t, text, `"message":"boom"`)
	assert.NotContains(t, text, "p@ss")
	_, isError = f.call("get_trace", `{"library_id":1,"trace_id":"N/A"}`)
	assert.True(t, isError)
}

func TestMCPHidesInternalErrorsAndLimitsCalls(t *testing.T) {
	f := newMCPFixture(t)
	f.source.err = errors.New("dial tcp 10.0.0.8:9000 refused")
	text, isError := f.call("search_logs", `{"library_id":1}`)
	assert.True(t, isError)
	assert.NotContains(t, text, "10.0.0.8")
	var audit dbmodel.QueryTokenAudit
	require.NoError(t, invoker.Db.Order("id desc").First(&audit).Error)
	assert.Equal(t, querytoken.AuditStatusFailed, audit.Status)
	assert.Contains(t, audit.ErrorMessage, "10.0.0.8")

	mcpLimiter = mcp.NewLimiter(1, time.Minute)
	f.source.err = nil
	_, isError = f.call("list_log_libraries", `{}`)
	assert.False(t, isError)
	text, isError = f.call("list_log_libraries", `{}`)
	assert.True(t, isError)
	assert.Contains(t, text, "过于频繁")
}
