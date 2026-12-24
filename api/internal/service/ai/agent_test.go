package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

type modelRequest struct {
	Messages   []Message         `json:"messages"`
	Tools      []json.RawMessage `json:"tools"`
	ToolChoice string            `json:"tool_choice"`
}

// fakeModel switches the AI setting to a local server
func fakeModel(t *testing.T, answer func(n int, req modelRequest) (int, string)) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req modelRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		status, body := answer(calls, req)
		calls++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	d, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ai.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.AutoMigrate(&dbmodel.AISetting{}); err != nil {
		t.Fatal(err)
	}
	old := invoker.Db
	invoker.Db = d
	t.Cleanup(func() {
		srv.Close()
		invoker.Db = old
		if raw, err := d.DB(); err == nil {
			_ = raw.Close()
		}
	})
	key := "k"
	if _, err = UpdateSetting(1, view.ReqUpdateAISetting{Enabled: true, BaseURL: srv.URL, Model: "m", APIKey: key}); err != nil {
		t.Fatal(err)
	}
}

func says(content string) string {
	raw, _ := json.Marshal(content)
	return `{"choices":[{"message":{"role":"assistant","content":` + string(raw) + `}}]}`
}

const asksForLogs = `{"choices":[{"message":{"role":"assistant","content":null,"reasoning_content":"hm","tool_calls":[{"id":"c1","type":"function","extra_content":{"google":{"sig":"x"}},"function":{"name":"search_logs","arguments":"{\"keyword\":\"stock\"}"}}]}}]}`

func testSession(run func(name string) (string, bool)) (Session, *[]view.AIStep) {
	steps := &[]view.AIStep{}
	return Session{
		Tools:   []Tool{{Name: "search_logs", Parameters: map[string]interface{}{"type": "object"}}},
		RunTool: func(_ context.Context, name string, _ json.RawMessage) (string, bool) { return run(name) },
		OnStep:  func(step view.AIStep) { *steps = append(*steps, step) },
	}, steps
}

func TestAnalyzeWithQueries(t *testing.T) {
	fakeModel(t, func(n int, req modelRequest) (int, string) {
		if len(req.Tools) != 1 || req.ToolChoice != "auto" {
			t.Errorf("tools = %d choice = %q", len(req.Tools), req.ToolChoice)
		}
		if strings.Contains(fmt.Sprint(req.Messages), "hunter2") {
			t.Error("a secret was sent")
		}
		if n == 0 {
			return 200, asksForLogs
		}
		call, result := req.Messages[2], req.Messages[3]
		if call.ReasoningContent != "hm" || len(call.ToolCalls) != 1 || !strings.Contains(string(call.ToolCalls[0].ExtraContent), "sig") {
			t.Errorf("the request of the model must be sent back: %+v", call)
		}
		if result.Role != "tool" || result.ToolCallID != "c1" || result.Content != "[Q1]\nstock is down" {
			t.Errorf("result = %+v", result)
		}
		return 200, says(`{"conclusion":"库存服务不可用","confidence":"high","evidence":[{"id":"Q1","reason":"r"},{"id":"M1"},{"id":"C2"}]}`)
	})
	input := testInput()
	recent, before := 95.0, 99.9
	input.Metrics = []view.ServiceMetrics{{Service: "stock"}, {Service: "order", Items: []view.ServiceMetric{{Name: "service_sla", Unit: "%", Recent: &recent, Before: &before}}}}
	input.Compare = &view.TraceCompare{Service: "order", Endpoint: "/order", Samples: 5, Current: 90, Normal: 20, Steps: []view.TraceCompareStep{{Status: view.TraceStepSlower, Service: "pay", Name: "/pay", CurrentSelf: 70, NormalSelf: 5}}}
	input.Background = "password=hunter2"
	p, err := Prepare(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	session, steps := testSession(func(string) (string, bool) { return "stock is down", false })
	res, err := p.Analyze(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, e := range res.Evidence {
		got += e.Type + " "
	}
	if got != "query metric compare " || res.Confidence != "high" || res.SpanCount != 2 {
		t.Fatalf("evidence = %s, res = %+v", got, res)
	}
	if len(*steps) != 2 || (*steps)[0].Status != "running" || (*steps)[1].Status != "done" || len(res.Steps) != 1 || len(res.Metrics) != 1 || res.Compare == nil {
		t.Fatalf("steps = %+v, res = %+v", *steps, res)
	}
	if !strings.Contains(p.prompt, "成功率 95.00%（之前 99.90%，") || !strings.Contains(p.prompt, "变慢的步骤：/pay") {
		t.Fatalf("prompt = %s", p.prompt)
	}
}

func TestAnalyzeWithoutToolSupport(t *testing.T) {
	fakeModel(t, func(n int, req modelRequest) (int, string) {
		if len(req.Tools) > 0 {
			return 400, `{"error":"tools are not supported"}`
		}
		return 200, says(`{"conclusion":"x","confidence":"low"}`)
	})
	p, err := Prepare(testInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session, _ := testSession(nil)
	res, err := p.Analyze(context.Background(), session)
	if err != nil || !res.ToolsUnsupported || res.Conclusion != "x" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestAnalyzeKeepsRealErrors(t *testing.T) {
	calls := 0
	fakeModel(t, func(int, modelRequest) (int, string) { calls++; return 401, "bad key" })
	p, err := Prepare(testInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session, _ := testSession(nil)
	if _, err = p.Analyze(context.Background(), session); err == nil || !strings.Contains(err.Error(), "bad key") || calls != 1 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
}

func TestQueriesAreLimitedAndFormatIsRepaired(t *testing.T) {
	runs := 0
	fakeModel(t, func(_ int, req modelRequest) (int, string) {
		last := req.Messages[len(req.Messages)-1].Content
		switch {
		case strings.Contains(last, "重新输出"):
			return 200, says(`{"conclusion":"done","confidence":"low"}`)
		case req.ToolChoice == "none":
			return 200, says("库存服务有问题")
		}
		return 200, asksForLogs
	})
	p, err := Prepare(testInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session, _ := testSession(func(string) (string, bool) { runs++; return strings.Repeat("错", AgentResultBytes), false })
	res, err := p.Analyze(context.Background(), session)
	if err != nil || res.Conclusion != "done" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if runs == 0 || runs > 4 {
		t.Fatalf("the size of all results must be limited, %d queries ran", runs)
	}
}

func TestAsk(t *testing.T) {
	fakeModel(t, func(n int, req modelRequest) (int, string) {
		if n == 0 {
			return 200, asksForLogs
		}
		var roles []string
		for _, m := range req.Messages {
			roles = append(roles, m.Role)
		}
		if got := strings.Join(roles, " "); got != "system user assistant user assistant tool" {
			t.Errorf("roles = %s", got)
		}
		if q := req.Messages[3].Content; strings.Contains(q, "13812345678") || !strings.Contains(q, "下单") {
			t.Errorf("question = %q", q)
		}
		if !strings.Contains(req.Messages[5].Content, "查询失败：没有权限") {
			t.Errorf("result = %q", req.Messages[5].Content)
		}
		return 200, says("<think>x</think>是的")
	})
	p, err := Prepare(testInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session, _ := testSession(func(string) (string, bool) { return "没有权限", true })
	session.QueryOffset = 3
	answer, err := p.Ask(context.Background(), session, "13812345678 下单也受影响吗", []view.AITurn{{Answer: "支付失败"}})
	if err != nil || answer.Text != "是的" || len(answer.Steps) != 1 || answer.Steps[0].Id != "Q4" || answer.Steps[0].Status != "failed" {
		t.Fatalf("answer = %+v, err = %v", answer, err)
	}
}

func TestPrepareNeedsSomething(t *testing.T) {
	fakeModel(t, func(int, modelRequest) (int, string) { return 500, "" })
	if _, err := Prepare(AnalyzeInput{}, nil); err == nil {
		t.Fatal("an empty input must be refused")
	}
	if _, err := Prepare(AnalyzeInput{Background: "告警"}, nil); err != nil {
		t.Fatal(err)
	}
}
