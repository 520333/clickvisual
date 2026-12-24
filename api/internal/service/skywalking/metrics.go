package skywalking

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	metricsRecent = 5 * time.Minute // on both sides of the given moment
	metricsBefore = time.Hour
)

type metricDef struct {
	name       string
	expression string
	unit       string
}

var (
	// success rates are stored as 1/100 of a percent
	serviceMetrics = []metricDef{
		{"service_resp_time", "service_resp_time", "ms"},
		{"service_sla", "service_sla/100", "%"},
		{"service_cpm", "service_cpm", "cpm"},
	}
	endpointMetrics = []metricDef{
		{"endpoint_resp_time", "endpoint_resp_time", "ms"},
		{"endpoint_sla", "endpoint_sla/100", "%"},
		{"endpoint_cpm", "endpoint_cpm", "cpm"},
	}
	instanceMetrics = []metricDef{
		{"instance_jvm_cpu", "instance_jvm_cpu", "%"},
		{"instance_jvm_memory_heap", "instance_jvm_memory_heap", "bytes"},
		{"instance_jvm_memory_heap_max", "instance_jvm_memory_heap_max", "bytes"},
		{"instance_jvm_old_gc_time", "instance_jvm_old_gc_time", "ms/min"},
		{"instance_jvm_young_gc_time", "instance_jvm_young_gc_time", "ms/min"},
		{"instance_jvm_thread_live_count", "instance_jvm_thread_live_count", "count"},
	}
)

type expressionResult struct {
	Error   *string `json:"error"`
	Results []struct {
		Values []struct {
			ID    *string `json:"id"`
			Value *string `json:"value"`
		} `json:"values"`
	} `json:"results"`
}

// QueryServiceMetrics compares the minutes around at with the hour before them.
// Metrics without any data are left out, so an unknown service gives no items.
func QueryServiceMetrics(ctx context.Context, conf Config, service, instance, endpoint string, at time.Time) (view.ServiceMetrics, error) {
	res := view.ServiceMetrics{Service: service, Instance: instance, Endpoint: endpoint, Items: []view.ServiceMetric{}}
	recentStart, end := at.Add(-metricsRecent), at.Add(metricsRecent)
	if now := time.Now(); end.After(now) {
		end = now
	}
	if !recentStart.Before(end) {
		recentStart = end.Add(-metricsRecent)
	}
	start := recentStart.Add(-metricsBefore)
	zone := serverZone(ctx, conf)

	entity := func(extra, value string) map[string]interface{} {
		// normal: monitored by an agent, not guessed from the calls of others
		e := map[string]interface{}{"serviceName": service, "normal": true}
		if extra != "" {
			e[extra] = value
		}
		return e
	}
	var defs []metricDef
	variables := map[string]interface{}{"duration": minuteDuration(start.In(zone), end.In(zone))}
	var params, fields strings.Builder
	add := func(variable string, e map[string]interface{}, list []metricDef) {
		variables[variable] = e
		fmt.Fprintf(&params, ", $%s: Entity!", variable)
		for _, def := range list {
			fmt.Fprintf(&fields, "  m%d: execExpression(expression: %q, entity: $%s, duration: $duration, debug: false, dumpDBRsp: false) { error results { values { id value } } }\n",
				len(defs), def.expression, variable)
			defs = append(defs, def)
		}
	}
	add("service", entity("", ""), serviceMetrics)
	if endpoint != "" {
		add("endpoint", entity("endpointName", endpoint), endpointMetrics)
	}
	if instance != "" {
		add("instance", entity("serviceInstanceName", instance), instanceMetrics)
	}
	var data map[string]*expressionResult
	text := "query metrics($duration: Duration!" + params.String() + ") {\n" + fields.String() + "}"
	if err := query(ctx, conf, text, variables, &data); err != nil {
		return res, err
	}
	for i, def := range defs {
		if item, ok := summarize(def, data["m"+strconv.Itoa(i)], start, recentStart); ok {
			res.Items = append(res.Items, item)
		}
	}
	return res, nil
}

func summarize(def metricDef, result *expressionResult, start, recentStart time.Time) (view.ServiceMetric, bool) {
	item := view.ServiceMetric{Name: def.name, Unit: def.unit}
	if result == nil || (result.Error != nil && *result.Error != "") || len(result.Results) == 0 {
		return item, false
	}
	var recentSum, beforeSum float64
	var recentCount, beforeCount int
	for i, point := range result.Results[0].Values {
		if point.Value == nil {
			continue
		}
		value, err := strconv.ParseFloat(*point.Value, 64)
		if err != nil {
			continue
		}
		// the id is the time in milliseconds, one value per minute
		at := start.Truncate(time.Minute).Add(time.Duration(i) * time.Minute)
		if point.ID != nil {
			if ms, err := strconv.ParseInt(*point.ID, 10, 64); err == nil && ms > 1e12 {
				at = time.UnixMilli(ms)
			}
		}
		if recentCount+beforeCount == 0 || value < item.Min {
			item.Min = value
		}
		if recentCount+beforeCount == 0 || value > item.Max {
			item.Max = value
		}
		if at.Before(recentStart.Truncate(time.Minute)) {
			beforeSum, beforeCount = beforeSum+value, beforeCount+1
		} else {
			recentSum, recentCount = recentSum+value, recentCount+1
		}
	}
	if recentCount > 0 {
		avg := recentSum / float64(recentCount)
		item.Recent = &avg
	}
	if beforeCount > 0 {
		avg := beforeSum / float64(beforeCount)
		item.Before = &avg
	}
	return item, recentCount+beforeCount > 0
}

var zones sync.Map // endpoint -> *time.Location

// serverZone is the time zone OAP reads time ranges in
func serverZone(ctx context.Context, conf Config) *time.Location {
	key := conf.endpoint()
	if zone, ok := zones.Load(key); ok {
		return zone.(*time.Location)
	}
	var res struct {
		Info *struct {
			Timezone string `json:"timezone"`
		} `json:"info"`
	}
	if err := query(ctx, conf, `query { info: getTimeInfo { timezone } }`, nil, &res); err != nil || res.Info == nil {
		return time.Local
	}
	// like +0800
	parsed, err := time.Parse("-0700", strings.TrimSpace(res.Info.Timezone))
	if err != nil {
		return time.Local
	}
	_, offset := parsed.Zone()
	zone := time.FixedZone(res.Info.Timezone, offset)
	zones.Store(key, zone)
	return zone
}

// MetricTarget is one instance of a service in a trace
type MetricTarget struct{ Service, Instance, Endpoint string }

// MetricTargets picks the instances most likely involved in a problem:
// where it failed, deepest first, then the entry of the request, then the slowest ones.
func MetricTargets(spans []view.TraceSpan, max int) []MetricTarget {
	order := make([]*view.TraceSpan, 0, len(spans)+1)
	for i := range spans {
		order = append(order, &spans[i])
	}
	entry := EntrySpan(spans)
	rank := func(span *view.TraceSpan) int {
		switch {
		case span.IsError:
			return 0
		case span == entry:
			return 1
		}
		return 2
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.IsError {
			return a.StartTime > b.StartTime
		}
		return a.EndTime-a.StartTime > b.EndTime-b.StartTime
	})
	res, seen := []MetricTarget{}, map[string]bool{}
	for _, span := range order {
		key := span.ServiceCode + "\n" + span.ServiceInstanceName
		if span.ServiceCode == "" || seen[key] || len(res) >= max {
			continue
		}
		seen[key] = true
		target := MetricTarget{Service: span.ServiceCode, Instance: span.ServiceInstanceName}
		for i := range spans {
			if spans[i].Type == "Entry" && spans[i].ServiceCode == span.ServiceCode {
				target.Endpoint = spans[i].EndpointName
				break
			}
		}
		res = append(res, target)
	}
	return res
}
