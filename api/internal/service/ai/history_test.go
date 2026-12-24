package ai

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func demoStack() string {
	frames := func(format string, n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "\tat "+format+"\n", i)
		}
		return b.String()
	}
	return "org.springframework.web.client.ResourceAccessException: I/O error\n" +
		frames("org.springframework.web.client.RestClient.call(RestClient.java:%d)", 8) +
		"\tat com.demo.pay.PayClient.post(PayClient.java:209)\n" +
		"\tat com.demo.pay.PayService$$SpringCGLIB$$0.pay(<generated>)\n" +
		frames("java.base/java.lang.reflect.Method.invoke(Method.java:%d)", 100) +
		"\tat com.demo.pay.PayController.create(PayController.java:49)\n" +
		frames("org.apache.catalina.core.ApplicationFilterChain.doFilter(ApplicationFilterChain.java:%d)", 100) +
		"Caused by: javax.net.ssl.SSLHandshakeException: Remote host terminated the handshake\n" +
		frames("java.net.http/jdk.internal.net.http.common.SSLTube.run(SSLTube.java:%d)", 60) +
		"Caused by: java.net.SocketException: Connection reset\n" +
		frames("java.base/sun.nio.ch.SocketChannelImpl.read(SocketChannelImpl.java:%d)", 4) +
		"\t... 11 common frames omitted\n"
}

func demoLog(level, message string) map[string]interface{} {
	raw, _ := json.Marshal(map[string]interface{}{"@timestamp": "x", "level": level, "message": message,
		"logger_name": "com.demo.pay.PayClient", "stack_trace": demoStack()})
	return map[string]interface{}{"_time_nanosecond_": "t1", "_container_name_": "pay", "_pod_name_": "pay-1", "_raw_log_": string(raw)}
}

func TestCompactStack(t *testing.T) {
	got := compactStack(demoStack())
	for _, want := range []string{"ResourceAccessException", "SSLHandshakeException", "SocketException", "PayClient.java:209", "PayController.java:49", "SSLTube.java:0", "省略"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is missing", want)
		}
	}
	if strings.Contains(got, "CGLIB") || strings.Contains(got, "ApplicationFilterChain") || len(got) > 1500 {
		t.Errorf("not folded, %d bytes:\n%s", len(got), got)
	}
	for _, text := range []string{"", "plain\nat noon we met", "panic: x\n\ngoroutine 1 [running]:\nmain.main()\n\t/app/main.go:12"} {
		if got := compactStack(text); got != text && !strings.Contains(text, "noon") {
			t.Errorf("%q changed to %q", text, got)
		}
	}
}

func TestEvidenceReadsJSONRawLog(t *testing.T) {
	log := demoLog("ERROR", "call failed: path=/api/pay")
	before := len(log)
	items := buildEvidence(AnalyzeInput{Logs: []map[string]interface{}{log}}, mustRedactor(t), 0)
	if len(items) != 1 || items[0].Level != "ERROR" || items[0].priority != priorityError {
		t.Fatalf("items = %+v", items)
	}
	if text := items[0].text; !strings.HasPrefix(text, "call failed") || !strings.Contains(text, "SSLHandshakeException") || strings.Contains(text, `\n`) {
		t.Fatalf("text = %s", text)
	}
	if len(log) != before {
		t.Fatal("the log must not be changed")
	}
}

func TestSimilarLogs(t *testing.T) {
	log := demoLog("ERROR", "call pay channel failed 1024: path=/api/pay/88 user=\"tom\"")
	q, ok := SimilarLogs(AnalyzeInput{Logs: []map[string]interface{}{{"level": "INFO", "message": "ok"}, log}})
	if !ok || q.Column != "_raw_log_" || q.Time != "t1" || !reflect.DeepEqual(q.GroupBy, []string{"_container_name_", "_pod_name_"}) {
		t.Fatalf("q = %+v %v", q, ok)
	}
	want := []string{"call pay channel failed", "org.springframework.web.client.ResourceAccessException", "com.demo.pay.PayClient"}
	if !reflect.DeepEqual(q.Contains, want) {
		t.Fatalf("contains = %q", q.Contains)
	}

	// a selected warning gives way to a real error, but is used when there is none
	warn := map[string]interface{}{"_time_nanosecond_": "t2", "level": "WARN", "message": "库存不足 sku=12"}
	isWarn := func(l map[string]interface{}) bool { return LogTime(l) == "t2" }
	if q, _ = SimilarLogs(AnalyzeInput{Logs: []map[string]interface{}{log, warn}, IsTarget: isWarn}); q.Time != "t1" {
		t.Fatalf("q = %+v", q)
	}
	if q, ok = SimilarLogs(AnalyzeInput{Logs: []map[string]interface{}{warn}, IsTarget: isWarn}); !ok || q.Column != "message" || !reflect.DeepEqual(q.Contains, []string{"库存不足 sku"}) {
		t.Fatalf("q = %+v %v", q, ok)
	}
	for _, l := range []map[string]interface{}{{"level": "INFO", "message": "everything fine"}, {"level": "ERROR", "message": "12345"}} {
		if q, ok = SimilarLogs(AnalyzeInput{Logs: []map[string]interface{}{l}}); ok {
			t.Fatalf("nothing to compare in %v, got %+v", l, q)
		}
	}
}

func TestHistoryTextIsRedacted(t *testing.T) {
	r := mustRedactor(t)
	h := &view.LogHistory{Contains: []string{"call 13812345678"}, Total: 7, LastHour: 3, HasYesterday: true,
		Groups: []view.LogHistoryGroup{{Field: "app", Items: []view.LogHistoryItem{{Value: "a@example.com", Count: 7}}}}}
	shown, _ := json.Marshal(redactHistory(h, r))
	for _, text := range []string{historyText(h, r), string(shown)} {
		if strings.Contains(text, "13812345678") || strings.Contains(text, "a@example") {
			t.Errorf("not redacted: %s", text)
		}
	}
	if text := historyText(h, r); !strings.Contains(text, "共 7 条") || !strings.Contains(text, "昨天") {
		t.Errorf("text = %s", text)
	}
	if historyText(nil, r) != "" || redactHistory(nil, r) != nil {
		t.Error("nil history")
	}
}
