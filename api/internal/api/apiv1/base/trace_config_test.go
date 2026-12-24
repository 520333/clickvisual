package base

import (
	"reflect"
	"testing"
)

func TestSanitizeTraceURLTemplate(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"http://skywalking.example.com:8081/layer/general/trace?traceId={traceId}", "http://skywalking.example.com:8081/layer/general/trace?traceId={traceId}"},
		{"  https://sw.example.com/trace/{traceId}  ", "https://sw.example.com/trace/{traceId}"},
		{"http://skywalking.example.com:8081/trace", ""},     // 没有占位符
		{"javascript:alert(1)//{traceId}", ""},               // 非 http(s)
		{"//sw.example.com/trace?traceId={traceId}", ""},     // 没有 scheme
		{"ftp://sw.example.com/trace?traceId={traceId}", ""}, // 非 http(s)
		{"http:///trace?traceId={traceId}", ""},              // 没有 host
	}
	for _, c := range cases {
		if got := sanitizeTraceURLTemplate(c.in); got != c.want {
			t.Errorf("sanitizeTraceURLTemplate(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNonEmptyStrings(t *testing.T) {
	got := nonEmptyStrings([]string{" trace_id ", "", "  ", "tid"})
	if want := []string{"trace_id", "tid"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := nonEmptyStrings(nil); len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

func TestLoadTraceConfigDefaults(t *testing.T) {
	cfg := LoadTraceConfig()
	if cfg.SkywalkingURL != "" {
		t.Fatalf("unconfigured url should be empty, got %q", cfg.SkywalkingURL)
	}
	if cfg.DetailEnabled {
		t.Fatal("trace detail should be off without an oap address")
	}
	if !reflect.DeepEqual(cfg.Fields, defaultTraceFields) {
		t.Fatalf("fields = %v, want defaults", cfg.Fields)
	}
	if !reflect.DeepEqual(cfg.IgnoreValues, defaultTraceIgnoreValues) {
		t.Fatalf("ignoreValues = %v, want defaults", cfg.IgnoreValues)
	}
}
