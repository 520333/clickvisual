package skywalking

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

type graphqlRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables"`
}

func fakeOAP(t *testing.T, answer func(graphqlRequest) string) Config {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req graphqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if strings.Contains(req.Query, "getTimeInfo") {
			_, _ = w.Write([]byte(`{"data":{"info":{"timezone":"+0900"}}}`))
			return
		}
		_, _ = w.Write([]byte(answer(req)))
	}))
	t.Cleanup(srv.Close)
	return Config{OapURL: srv.URL}
}

func TestQueryServiceMetrics(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	conf := fakeOAP(t, func(req graphqlRequest) string {
		d := req.Variables["duration"].(map[string]interface{})
		// the server is 9 hours ahead
		if d["start"] != "2026-01-02 1055" || d["end"] != "2026-01-02 1205" {
			t.Errorf("duration = %v", d)
		}
		if e := req.Variables["instance"].(map[string]interface{}); e["serviceName"] != "order" || e["serviceInstanceName"] != "order-1" || e["normal"] != true {
			t.Errorf("entity = %v", e)
		}
		if _, ok := req.Variables["endpoint"]; ok || !strings.Contains(req.Query, `m1: execExpression(expression: "service_sla/100", entity: $service`) {
			t.Errorf("query = %s", req.Query)
		}
		ms := func(minutes int) int64 { return at.Add(time.Duration(minutes) * time.Minute).UnixMilli() }
		return fmt.Sprintf(`{"data":{
			"m0":{"error":null,"results":[{"values":[{"id":"%d","value":"100"},{"id":"%d","value":"300"},{"id":"%d","value":null},{"id":"%d","value":"2000"}]}]},
			"m1":{"error":"no such metric","results":[]},
			"m2":{"error":null,"results":[{"values":[{"id":"1","value":null}]}]},
			"m3":null}}`, ms(-60), ms(-30), ms(-20), ms(0))
	})
	res, err := QueryServiceMetrics(context.Background(), conf, "order", "order-1", "", at)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("metrics without data must be left out: %+v", res.Items)
	}
	if m := res.Items[0]; m.Name != "service_resp_time" || *m.Recent != 2000 || *m.Before != 200 || m.Min != 100 || m.Max != 2000 {
		t.Fatalf("metric = %+v", m)
	}
}

func testTrace(id string, sqlMs int64, extra ...view.TraceSpan) []view.TraceSpan {
	return append([]view.TraceSpan{
		{TraceId: id, SegmentId: id + "a", SpanId: 0, ParentSpanId: -1, ServiceCode: "order", Type: "Entry", EndpointName: "POST:/pay", StartTime: 0, EndTime: 20 + sqlMs},
		{TraceId: id, SegmentId: id + "a", SpanId: 1, ParentSpanId: 0, ServiceCode: "order", Type: "Exit", EndpointName: "/stock", Peer: "10.0.0." + id, StartTime: 5, EndTime: 15 + sqlMs},
		{TraceId: id, SegmentId: id + "b", SpanId: 0, ParentSpanId: -1, Refs: []view.TraceSpanRef{{ParentSegmentId: id + "a", ParentSpanId: 1}}, ServiceCode: "stock", Type: "Entry", EndpointName: "/stock", StartTime: 7, EndTime: 12 + sqlMs},
		{TraceId: id, SegmentId: id + "b", SpanId: 1, ParentSpanId: 0, ServiceCode: "stock", Type: "Exit", EndpointName: "Mysql/query", StartTime: 8, EndTime: 8 + sqlMs},
	}, extra...)
}

func TestCompareTrace(t *testing.T) {
	cache := func(id string) view.TraceSpan {
		return view.TraceSpan{TraceId: id, SegmentId: id + "a", SpanId: 2, ParentSpanId: 0, ServiceCode: "order", Type: "Exit", EndpointName: "Redis/get", StartTime: 1, EndTime: 3}
	}
	samples := map[string][]view.TraceSpan{
		"1": testTrace("1", 30, cache("1")), "2": testTrace("2", 40, cache("2")), "3": testTrace("3", 50, cache("3")),
		"9": testTrace("9", 5000), // the analysed trace itself
	}
	failed := testTrace("4", 1)
	failed[3].IsError = true
	samples["4"] = failed
	order := []string{"9", "1", "2", "3", "4"}
	current := testTrace("9", 5000, view.TraceSpan{TraceId: "9", SegmentId: "9a", SpanId: 3, ParentSpanId: 0, ServiceCode: "order", Type: "Exit", EndpointName: "/retry", StartTime: 2, EndTime: 4})

	for name, v2 := range map[string]bool{"queryTraces": true, "queryBasicTraces": false} {
		t.Run(name, func(t *testing.T) {
			conf := fakeOAP(t, func(req graphqlRequest) string {
				reply := func(v interface{}) string {
					raw, _ := json.Marshal(map[string]interface{}{"data": v})
					return string(raw)
				}
				if strings.Contains(req.Query, "hasQueryTracesV2Support") {
					if v2 {
						return `{"data":{"v2":true}}`
					}
					return `{"errors":[{"message":"unknown field"}]}`
				}
				if id, ok := req.Variables["traceId"].(string); ok {
					return reply(map[string]interface{}{"trace": map[string]interface{}{"spans": samples[id]}})
				}
				c := req.Variables["condition"].(map[string]interface{})
				if c["serviceId"] != "b3JkZXI=.1" || c["endpointId"] != "b3JkZXI=.1_UE9TVDovcGF5" || c["traceState"] != "SUCCESS" {
					t.Errorf("condition = %v", c)
				}
				var traces []map[string]interface{}
				for _, id := range order {
					if v2 {
						traces = append(traces, map[string]interface{}{"spans": samples[id]})
					} else {
						traces = append(traces, map[string]interface{}{"traceIds": []string{id}})
					}
				}
				return reply(map[string]interface{}{"list": map[string]interface{}{"traces": traces}})
			})
			res, err := CompareTrace(context.Background(), conf, current, time.Now())
			if err != nil || res == nil {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if res.Samples != 3 || res.Current != 5020 || res.Normal != 60 || res.Endpoint != "POST:/pay" {
				t.Fatalf("res = %+v", res)
			}
			got := ""
			for _, s := range res.Steps {
				got += fmt.Sprintf("%s %s %d/%d;", s.Status, s.Name, s.CurrentSelf, s.NormalSelf)
			}
			// only the slow query itself, not the callers waiting for it
			if want := "slower Mysql/query 5000/40;new /retry 2/0;missing Redis/get 0/2;"; got != want {
				t.Fatalf("steps = %s, want %s", got, want)
			}
		})
	}
}

func TestCompareTraceWithoutSamples(t *testing.T) {
	conf := fakeOAP(t, func(req graphqlRequest) string {
		if strings.Contains(req.Query, "hasQueryTracesV2Support") {
			return `{"data":{"v2":true}}`
		}
		return `{"data":{"list":{"traces":[]}}}`
	})
	if res, err := CompareTrace(context.Background(), conf, testTrace("9", 1), time.Now()); res != nil || err != nil {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if res, err := CompareTrace(context.Background(), conf, nil, time.Now()); res != nil || err != nil {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}
