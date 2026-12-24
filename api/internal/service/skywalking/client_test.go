package skywalking

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"":                               "",
		"oap:12800":                      "",
		"ftp://oap:12800":                "",
		"http://oap:12800":               "http://oap:12800/graphql",
		" http://oap:12800/ ":            "http://oap:12800/graphql",
		"https://sw.example.com/graphql": "https://sw.example.com/graphql",
	} {
		if got := (Config{OapURL: in}).endpoint(); got != want {
			t.Errorf("endpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQueryTrace(t *testing.T) {
	at := time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if r.URL.Path != "/graphql" || user != "u" || pass != "p" {
			t.Errorf("path=%s user=%s", r.URL.Path, user)
		}
		var body struct {
			Query     string `json:"query"`
			Variables struct {
				TraceID  string            `json:"traceId"`
				Duration map[string]string `json:"duration"`
			} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		d := body.Variables.Duration
		if body.Variables.TraceID != "t-1" || d["start"] != "2026-12-19 1030" || d["end"] != "2026-12-21 1030" || d["step"] != "MINUTE" {
			t.Errorf("variables = %+v", body.Variables)
		}
		if !strings.Contains(body.Query, "debug: false") {
			t.Error("debug must be sent explicitly")
		}
		_, _ = w.Write([]byte(`{"data":{"trace":{"spans":[{"traceId":"t-1","segmentId":"s","spanId":0,"parentSpanId":-1,"refs":[],"serviceCode":"order","startTime":1766226600000,"endTime":1766226600120,"isError":true,"tags":[{"key":"url","value":"/a"}],"logs":[{"time":1,"data":[{"key":"stack","value":"x"}]}]}]}}}`))
	}))
	defer srv.Close()
	spans, err := QueryTrace(context.Background(), Config{OapURL: srv.URL, Username: "u", Password: "p"}, "t-1", at)
	if err != nil {
		t.Fatal(err)
	}
	if len(spans) != 1 || spans[0].ServiceCode != "order" || !spans[0].IsError || spans[0].EndTime-spans[0].StartTime != 120 || spans[0].Logs[0].Data[0].Key != "stack" {
		t.Fatalf("spans = %+v", spans)
	}
}

func TestQueryTraceFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr bool
	}{
		"graphql error": {200, `{"errors":[{"message":"boom"}]}`, true},
		"not json":      {200, `<html>`, true},
		"http error":    {502, ``, true},
		"unknown trace": {200, `{"data":{"trace":{"spans":[]}}}`, false},
		"null trace":    {200, `{"data":{"trace":null}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			spans, err := QueryTrace(context.Background(), Config{OapURL: srv.URL}, "t", time.Now())
			if (err != nil) != tc.wantErr || (!tc.wantErr && (spans == nil || len(spans) != 0)) {
				t.Fatalf("spans=%v err=%v", spans, err)
			}
		})
	}
}
