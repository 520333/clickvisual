package ai

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func mustRedactor(t *testing.T, custom ...string) *redactor {
	t.Helper()
	r, err := newRedactor(custom)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRedactHidesSecrets(t *testing.T) {
	r := mustRedactor(t)
	for in, secret := range map[string]string{
		"用户13812345678登录":                     "13812345678",
		"tel +8613812345678":                  "13812345678",
		"id 11010519491231002X ok":            "11010519491231002X",
		"card 4111111111111111":               "4111111111111111",
		"mail to foo.bar@example.com.cn":      "foo.bar",
		"password=hunter2&a=1":                "hunter2",
		`{"userPassword":"hun\"ter2","a":1}`:  "ter2",
		`{\"password\":\"hunter2\",\"a\":1}`:  "hunter2",
		"db.password: 'hun ter2'":             "ter2",
		"Authorization: Bearer abcdef123456":  "abcdef123456",
		"Authorization: Basic dXNlcjpwYXNz":   "dXNlcjpwYXNz",
		"got bearer abcdef123456":             "abcdef123456",
		"access_token=abc.def-1":              "abc.def-1",
		"Cookie: sid=abc; theme=dark":         "abc",
		"jwt eyJhbGciOi.eyJzdWIi.c2ln":        "eyJzdWIi",
		"jdbc mysql://root:hunter2@db:3306/a": "hunter2",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----": "MIIabc",
	} {
		if got := r.text(in); strings.Contains(got, secret) {
			t.Errorf("%q leaked: %q", in, got)
		}
	}
}

func TestRedactKeepsUsefulText(t *testing.T) {
	r := mustRedactor(t)
	for _, in := range []string{
		"orderId=1790000000000000123 took 1766226600000 ms",
		"java.lang.NullPointerException at com.foo.Bar(Bar.java:12)",
		"connect to 10.0.0.1:3306 failed, status 500",
	} {
		if got := r.text(in); got != in {
			t.Errorf("%q changed to %q", in, got)
		}
	}
}

func TestRedactCustomPatterns(t *testing.T) {
	if got := mustRedactor(t, "", `\b10\.\d+\.\d+\.\d+\b`).text("host 10.1.2.3 down"); strings.Contains(got, "10.1.2.3") {
		t.Fatal(got)
	}
	if _, err := newRedactor([]string{"("}); err == nil {
		t.Fatal("a broken pattern must not be ignored")
	}
}

func testInput() AnalyzeInput {
	logs := make([]map[string]interface{}, 0)
	for i := 0; i < 300; i++ {
		logs = append(logs, map[string]interface{}{"_time_nanosecond_": fmt.Sprintf("t%03d", i), "level": "INFO", "message": "step " + strings.Repeat(string(rune('a'+i%26)), i/26+1) + " done"})
	}
	logs[150] = map[string]interface{}{"_time_nanosecond_": "t150", "level": "ERROR", "container_name": "order", "message": "pay failed for 13812345678", "stack_trace": "java.lang.X\n" + strings.Repeat("at a.b.C\n", 2000) + "Caused by: root password=hunter2"}
	logs[200] = map[string]interface{}{"_time_nanosecond_": "t200", "level": "ERROR", "message": "retry 1"}
	logs[201] = map[string]interface{}{"_time_nanosecond_": "t201", "level": "ERROR", "message": "retry 2"}
	return AnalyzeInput{
		Logs:     logs,
		IsTarget: func(log map[string]interface{}) bool { return LogTime(log) == "t150" },
		Spans: []view.TraceSpan{
			{SegmentId: "b", SpanId: 1, StartTime: 20, EndTime: 30, ServiceCode: "pay", EndpointName: "/pay", IsError: true, Tags: []view.TraceKeyValue{{Key: "password", Value: "hunter2"}}},
			{SegmentId: "a", SpanId: 0, StartTime: 10, EndTime: 100, ServiceCode: "order", EndpointName: "/order"},
		},
	}
}

func TestBuildEvidence(t *testing.T) {
	const maxBytes = 12000
	items := buildEvidence(testInput(), mustRedactor(t), maxBytes)
	prompt := buildAnalyzePrompt(items)
	if len(prompt)+len(analyzeSystemPrompt) > maxBytes {
		t.Fatalf("prompt of %d bytes is over the limit", len(prompt))
	}
	for _, secret := range []string{"hunter2", "13812345678"} {
		if strings.Contains(prompt, secret) {
			t.Fatalf("%s was not redacted", secret)
		}
	}
	for _, want := range []string{"pay failed", "Caused by: root", "用户选中的日志", "相似日志共 2 条", "/pay", "/order"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Index(prompt, "/order") > strings.Index(prompt, "/pay") {
		t.Error("spans should be ordered by start time")
	}
}

func TestParseAnalysis(t *testing.T) {
	items := buildEvidence(testInput(), mustRedactor(t), 0)
	res, err := parseAnalysis("<think>{x}</think>```json\n"+`{"conclusion":"支付失败","confidence":"High","evidence":[{"id":"[S2]","reason":"r"},{"id":"L999"},{"id":"S2"}],"suggestions":["a"]}`+"\n```", items)
	if err != nil {
		t.Fatal(err)
	}
	if res.Confidence != "high" || len(res.Evidence) != 1 || res.Evidence[0].SpanKey != "b:1" || res.SpanCount != 2 || res.Unknowns == nil {
		t.Fatalf("res = %+v", res)
	}
	res, err = parseAnalysis(`{"conclusion":"x","confidence":"high","evidence":[{"id":"L999"}]}`, items)
	if err != nil || res.Confidence != "low" {
		t.Fatalf("a conclusion without real evidence must be low confidence: %+v %v", res, err)
	}
	for _, bad := range []string{"sorry", `{"conclusion":" "}`} {
		if _, err = parseAnalysis(bad, items); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestShortenKeepsRunes(t *testing.T) {
	if got := shorten(strings.Repeat("错误", 1000), 100); strings.ContainsRune(got, '\uFFFD') || !strings.Contains(got, "省略") {
		t.Fatalf("got %q", got)
	}
}

func TestAnalyzeGuard(t *testing.T) {
	now := time.Unix(1000, 0)
	g := NewAnalyzeGuard()
	g.now = func() time.Time { return now }
	for i := 0; i < analyzeLimitCount; i++ {
		if !g.Allow(1) {
			t.Fatalf("call %d refused", i)
		}
	}
	if g.Allow(1) || !g.Allow(2) {
		t.Fatal("the limit must apply per user")
	}
	g.Put("k", view.RespAIAnalyze{Conclusion: "x"})
	if res, ok := g.Get("k"); !ok || res.Conclusion != "x" {
		t.Fatal("cached result expected")
	}
	now = now.Add(analyzeLimitWindow)
	if _, ok := g.Get("k"); ok || !g.Allow(1) {
		t.Fatal("cache and limit should expire")
	}
	for i := 0; i < analyzeCacheSize*2; i++ {
		g.Put(fmt.Sprint(i), view.RespAIAnalyze{})
	}
	if len(g.cache) > analyzeCacheSize {
		t.Fatalf("cache grew to %d", len(g.cache))
	}
}
