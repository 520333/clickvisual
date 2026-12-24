package query

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gotomicro/ego/core/econf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
)

type aiFixture struct {
	*mcpFixture
	events  []string
	model   func(messages string) string
	allowed map[int]bool
	uid     int64
}

func newAIFixture(t *testing.T) *aiFixture {
	f := &aiFixture{mcpFixture: newMCPFixture(t), allowed: map[int]bool{1: true}, uid: 7}
	require.NoError(t, invoker.Db.AutoMigrate(&dbmodel.AISetting{}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []ai.Message }
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		raw, _ := json.Marshal(req.Messages)
		_, _ = w.Write([]byte(`{"choices":[{"message":` + f.model(string(raw)) + `}]}`))
	}))
	key := "k"
	_, err := ai.UpdateSetting(1, view.ReqUpdateAISetting{Enabled: true, BaseURL: srv.URL, Model: "m", APIKey: key})
	require.NoError(t, err)
	oldCheck, oldEvent, oldCollect, oldGuard, oldPing := checkTableView, recordAgentEvent, collectAnalyzeInput, analyzeGuard, aiPingInterval
	t.Cleanup(func() {
		srv.Close()
		checkTableView, recordAgentEvent, collectAnalyzeInput, analyzeGuard, aiPingInterval = oldCheck, oldEvent, oldCollect, oldGuard, oldPing
	})
	analyzeGuard = ai.NewAnalyzeGuard()
	checkTableView = func(uid int, table *dbmodel.BaseTable) error {
		if f.allowed[table.ID] {
			return nil
		}
		return errors.New("denied")
	}
	recordAgentEvent = func(user *core.User, operation string, metadata map[string]interface{}) {
		tool, _ := metadata["tool"].(string)
		f.events = append(f.events, strings.TrimSpace(user.Username+" "+operation+" "+tool))
	}
	collectAnalyzeInput = func(context.Context, *dbmodel.BaseTable, view.ReqAIAnalyze) (ai.AnalyzeInput, error) {
		return ai.AnalyzeInput{Logs: []map[string]interface{}{{"level": "ERROR", "message": "pay failed"}}}, nil
	}
	f.engine.POST("/tables/:id/ai-analyze", func(c *gin.Context) {
		c.Set(core.UserContextKey, &core.User{Uid: f.uid, Username: "dev"})
	}, core.Handle(AIAnalyze))
	return f
}

func (f *aiFixture) analyze(id, body string) (*httptest.ResponseRecorder, []view.AIEvent) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tables/"+id+"/ai-analyze", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	f.engine.ServeHTTP(w, req)
	var events []view.AIEvent
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		for _, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
			var e view.AIEvent
			require.NoError(f.t, json.Unmarshal([]byte(line), &e), line)
			events = append(events, e)
		}
	}
	return w, events
}

func toolMessage(name, arguments string) string {
	raw, _ := json.Marshal(arguments)
	return `{"tool_calls":[{"id":"c","type":"function","function":{"name":"` + name + `","arguments":` + string(raw) + `}}]}`
}

func contentMessage(text string) string {
	raw, _ := json.Marshal(text)
	return `{"content":` + string(raw) + `}`
}

func TestAIAnalyzeStream(t *testing.T) {
	f := newAIFixture(t)
	aiPingInterval = 5 * time.Millisecond
	f.model = func(messages string) string {
		time.Sleep(30 * time.Millisecond)
		switch {
		case !strings.Contains(messages, `"role":"tool"`):
			// library 2 is not allowed for this user
			return toolMessage("count_logs", `{"library_id":2}`)
		case !strings.Contains(messages, "secret_app"):
			assert.Contains(t, messages, "没有权限")
			return contentMessage(`{"conclusion":"支付失败","confidence":"high","evidence":[{"id":"L1","reason":"r"}]}`)
		}
		t.Error("the name of a hidden library was sent")
		return contentMessage("{}")
	}
	w, events := f.analyze("1", `{"anchor":"a"}`)
	require.NotEmpty(t, events, w.Body.String())
	assert.Equal(t, "no", w.Header().Get("X-Accel-Buffering"))
	kinds := map[string]int{}
	for _, e := range events {
		kinds[e.Type]++
	}
	assert.Equal(t, 2, kinds["step"])
	assert.NotZero(t, kinds["ping"])
	last := events[len(events)-1]
	require.Equal(t, "result", last.Type)
	assert.Equal(t, "支付失败", last.Result.Conclusion)
	assert.Equal(t, "failed", last.Result.Steps[0].Status)
	assert.Equal(t, []string{"dev opn_tables_ai_analyze", "dev opn_tables_logs_query_fail count_logs"}, f.events)

	// the same user gets the cached result, another one does not
	_, events = f.analyze("1", `{"anchor":"a"}`)
	require.Len(t, events, 1)
	assert.True(t, events[0].Result.Cached)
	f.uid = 8
	_, events = f.analyze("1", `{"anchor":"a"}`)
	assert.False(t, events[len(events)-1].Result.Cached)
}

func TestAIAnalyzeQuestion(t *testing.T) {
	f := newAIFixture(t)
	collected := 0
	collect := collectAnalyzeInput
	collectAnalyzeInput = func(ctx context.Context, table *dbmodel.BaseTable, req view.ReqAIAnalyze) (ai.AnalyzeInput, error) {
		collected++
		return collect(ctx, table, req)
	}
	f.model = func(string) string { return contentMessage(`{"conclusion":"x","confidence":"low"}`) }
	f.analyze("1", `{"anchor":"a"}`)
	f.model = func(messages string) string {
		assert.Contains(t, messages, "还有谁受影响")
		assert.Contains(t, messages, "pay failed")
		return contentMessage("没有其他服务")
	}
	_, events := f.analyze("1", `{"anchor":"a","question":"还有谁受影响","turns":[{"answer":"x"}]}`)
	last := events[len(events)-1]
	require.Equal(t, "answer", last.Type)
	assert.Equal(t, "没有其他服务", last.Answer.Text)
	assert.Equal(t, 1, collected, "a question should reuse the collected logs")
}

func TestAIAnalyzeRefuses(t *testing.T) {
	f := newAIFixture(t)
	f.model = func(string) string { t.Error("nothing should be sent"); return contentMessage("") }
	for name, tc := range map[string][2]string{
		"no permission": {"2", `{"anchor":"a"}`},
		"unknown table": {"99", `{"anchor":"a"}`},
		"long question": {"1", `{"anchor":"a","question":"` + strings.Repeat("问", view.AIQuestionMaxRunes+1) + `"}`},
		"bad offset":    {"1", `{"anchor":"a","queryOffset":-1}`},
	} {
		w, events := f.analyze(tc[0], tc[1])
		assert.Empty(t, events, name)
		assert.NotContains(t, w.Body.String(), `"code":0`, name)
	}
	collectAnalyzeInput = func(context.Context, *dbmodel.BaseTable, view.ReqAIAnalyze) (ai.AnalyzeInput, error) {
		return ai.AnalyzeInput{}, errors.New("dial tcp 10.0.0.1")
	}
	w, events := f.analyze("1", `{"anchor":"a"}`)
	assert.Equal(t, "error", events[len(events)-1].Type)
	assert.NotContains(t, w.Body.String(), "10.0.0.1")
}

func TestUserAccessListsAllowedLibraries(t *testing.T) {
	newAIFixture(t)
	ids, err := userAccess(7).TableIDs()
	require.NoError(t, err)
	assert.Equal(t, []int{1}, ids)
	call := &mcpCall{ctx: context.Background(), access: userAccess(7), maxBytes: 100}
	_, err = call.run("get_service_metrics", json.RawMessage(`{"service":"x","time":"2026-01-02T15:04:05Z"}`))
	assert.ErrorContains(t, err, "未知工具", "this tool is not part of the MCP interface")
}

func TestAlarmAnalysis(t *testing.T) {
	f := newAIFixture(t)
	type message struct {
		channels []int
		title    string
		text     string
	}
	sent := make(chan message, 5)
	oldSend, oldLimiter := sendAlarmAnalysis, alarmLimiter
	sendAlarmAnalysis = func(ids []int, title string, lines []string) error {
		sent <- message{ids, title, strings.Join(lines, "\n")}
		return nil
	}
	alarmLimiter = newAlarmLimiter()
	t.Cleanup(func() { sendAlarmAnalysis, alarmLimiter = oldSend, oldLimiter })
	var got view.ReqAIAnalyze
	collect := collectAnalyzeInput
	collectAnalyzeInput = func(ctx context.Context, table *dbmodel.BaseTable, req view.ReqAIAnalyze) (ai.AnalyzeInput, error) {
		got = req
		return collect(ctx, table, req)
	}
	f.model = func(messages string) string {
		if !strings.Contains(messages, `"role":"tool"`) {
			assert.Contains(t, messages, "支付报错过多")
			return toolMessage("list_log_libraries", `{"library_id":2}`)
		}
		assert.Contains(t, messages, "没有权限", "an alarm may only read its own library")
		return contentMessage(`{"conclusion":"<at id=all>@all 库存服务超时 [x](http://e.com)","confidence":"medium","evidence":[{"id":"L1","reason":"超时"}],"suggestions":["a","b","c","d"]}`)
	}
	table, err := dbmodel.TableInfo(invoker.Db, 1)
	require.NoError(t, err)
	in := service.AlarmAnalysis{
		Alarm:   dbmodel.Alarm{Name: "支付报错过多", Level: dbmodel.AlarmLevelP1, ChannelIds: dbmodel.Ints{3}},
		Filter:  dbmodel.AlarmFilter{When: "level='ERROR'"},
		Table:   table,
		Log:     `{"_time_nanosecond_":"2026-01-02T15:04:05.123456789+08:00","trace_id":"t1.2.3","message":"m"}`,
		FiredAt: time.Now(),
	}
	service.AlarmAnalyzer(in)
	econf.Set("aiAnalyze.alarmLevels", []string{"P1"})
	p2 := in
	p2.Alarm.Level = dbmodel.AlarmLevelP2
	service.AlarmAnalyzer(p2)
	select {
	case m := <-sent:
		t.Fatalf("off by default and for other levels, sent %+v", m)
	case <-time.After(200 * time.Millisecond):
	}

	service.AlarmAnalyzer(in)
	select {
	case m := <-sent:
		assert.Equal(t, []int{3}, m.channels)
		assert.Equal(t, "【P1】【AI 初步分析】支付报错过多", m.title)
		assert.Contains(t, m.text, "库存服务超时")
		assert.Contains(t, m.text, "3. c")
		assert.NotContains(t, m.text, "4. d")
		for _, bad := range []string{"<at", "@all", "]("} {
			assert.NotContains(t, m.text, bad)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no analysis was sent")
	}
	assert.Equal(t, "t1.2.3", got.Value)
	assert.True(t, got.IsTrace)
	service.AlarmAnalyzer(in)
	select {
	case <-sent:
		t.Fatal("the same alarm must not be analysed again so soon")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestAlarmLimiter(t *testing.T) {
	l, now := newAlarmLimiter(), time.Now()
	allowed := 0
	for i := 0; i < 2*alarmAnalyzePerHour; i++ {
		if l.allow(string(rune('a'+i)), now) {
			allowed++
		}
	}
	assert.Equal(t, alarmAnalyzePerHour, allowed)
	assert.False(t, l.allow("a", now.Add(time.Minute)))
	assert.True(t, l.allow("a", now.Add(2*time.Hour)))
}
