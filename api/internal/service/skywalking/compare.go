package skywalking

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	compareSamples    = 10
	compareOldSamples = 5 // without queryTraces every sample is a request of its own
	compareMinSamples = 3
	compareMaxSlower  = 8
	compareMaxOther   = 5
	compareMinDiffMs  = 10
)

const queryTraces = `query samples($condition: TraceQueryCondition) {
  list: queryTraces(condition: $condition, debug: false) {
    traces { spans {` + spanFields + ` } }
  }
}`

const queryBasicTraces = `query samples($condition: TraceQueryCondition) {
  list: queryBasicTraces(condition: $condition, debug: false) {
    traces { traceIds isError }
  }
}`

// CompareTrace compares a trace with recent successful calls of the same endpoint.
// It returns nil when there are not enough of them.
func CompareTrace(ctx context.Context, conf Config, spans []view.TraceSpan, at time.Time) (*view.TraceCompare, error) {
	root := EntrySpan(spans)
	if root == nil || root.EndpointName == "" {
		return nil, nil
	}
	var samples [][]view.TraceSpan
	for _, window := range []time.Duration{time.Hour, 24 * time.Hour} {
		found, err := successfulTraces(ctx, conf, root, at, window)
		if err != nil {
			return nil, err
		}
		if samples = found; len(samples) >= compareMinSamples {
			return compareTraces(root, spans, samples), nil
		}
	}
	return nil, nil
}

// EntrySpan is the first entry of the request, the span its endpoint is named after
func EntrySpan(spans []view.TraceSpan) *view.TraceSpan {
	var root *view.TraceSpan
	for i := range spans {
		span := &spans[i]
		if span.Type != "Entry" {
			continue
		}
		if root == nil || len(span.Refs) == 0 && len(root.Refs) > 0 ||
			(len(span.Refs) == 0) == (len(root.Refs) == 0) && span.StartTime < root.StartTime {
			root = span
		}
	}
	return root
}

func successfulTraces(ctx context.Context, conf Config, root *view.TraceSpan, at time.Time, window time.Duration) ([][]view.TraceSpan, error) {
	serviceID := base64.StdEncoding.EncodeToString([]byte(root.ServiceCode)) + ".1"
	zone := serverZone(ctx, conf)
	condition := map[string]interface{}{
		"serviceId":     serviceID,
		"endpointId":    serviceID + "_" + base64.StdEncoding.EncodeToString([]byte(root.EndpointName)),
		"queryDuration": minuteDuration(at.Add(-window).In(zone), at.In(zone)),
		"traceState":    "SUCCESS",
		"queryOrder":    "BY_START_TIME",
		"paging":        map[string]int{"pageNum": 1, "pageSize": compareSamples},
	}
	var list struct {
		List *struct {
			Traces []struct {
				Spans    []view.TraceSpan `json:"spans"`
				TraceIDs []string         `json:"traceIds"`
			} `json:"traces"`
		} `json:"list"`
	}
	var support struct {
		V2 bool `json:"v2"`
	}
	// older servers do not know the field and answer with an error
	v2 := query(ctx, conf, `query { v2: hasQueryTracesV2Support }`, nil, &support) == nil && support.V2
	text := queryBasicTraces
	if v2 {
		text = queryTraces
	}
	if err := query(ctx, conf, text, map[string]interface{}{"condition": condition}, &list); err != nil {
		return nil, err
	}
	if list.List == nil {
		return nil, nil
	}
	var found [][]view.TraceSpan
	if v2 {
		for _, trace := range list.List.Traces {
			found = append(found, trace.Spans)
		}
	} else {
		ids, seen := []string{}, map[string]bool{root.TraceId: true}
		for _, trace := range list.List.Traces {
			if len(trace.TraceIDs) > 0 && !seen[trace.TraceIDs[0]] && len(ids) < compareOldSamples {
				seen[trace.TraceIDs[0]] = true
				ids = append(ids, trace.TraceIDs[0])
			}
		}
		found = make([][]view.TraceSpan, len(ids))
		var wg sync.WaitGroup
		for i, id := range ids {
			wg.Add(1)
			go func(i int, id string) {
				defer wg.Done()
				found[i], _ = QueryTrace(ctx, conf, id, at)
			}(i, id)
		}
		wg.Wait()
	}
	samples := make([][]view.TraceSpan, 0, len(found))
	for _, spans := range found {
		if usableSample(root, spans) {
			samples = append(samples, spans)
		}
	}
	return samples, nil
}

// usableSample skips the trace itself, failures deeper in the call and traces of other endpoints
func usableSample(root *view.TraceSpan, spans []view.TraceSpan) bool {
	for i := range spans {
		if spans[i].IsError || spans[i].TraceId == root.TraceId {
			return false
		}
	}
	entry := EntrySpan(spans)
	return entry != nil && entry.ServiceCode == root.ServiceCode && entry.EndpointName == root.EndpointName
}

type stepKey struct{ service, typ, name string }

type stepSum struct {
	total, self int64
	count       int
	peer        string
}

func compareTraces(root *view.TraceSpan, spans []view.TraceSpan, samples [][]view.TraceSpan) *view.TraceCompare {
	current := sumSteps(spans)
	normal := make([]map[stepKey]*stepSum, 0, len(samples))
	durations := make([]int64, 0, len(samples))
	keys := map[stepKey]bool{}
	for key := range current {
		keys[key] = true
	}
	for _, sample := range samples {
		steps := sumSteps(sample)
		for key := range steps {
			keys[key] = true
		}
		normal = append(normal, steps)
		entry := EntrySpan(sample)
		durations = append(durations, entry.EndTime-entry.StartTime)
	}
	res := &view.TraceCompare{
		Service: root.ServiceCode, Endpoint: root.EndpointName, Samples: len(samples),
		Current: root.EndTime - root.StartTime, Normal: median(durations), Steps: []view.TraceCompareStep{},
	}
	var slower, added, missing []view.TraceCompareStep
	for key := range keys {
		var totals, selves, counts []int64
		step := view.TraceCompareStep{Service: key.service, Type: key.typ, Name: key.name}
		for _, steps := range normal {
			if s := steps[key]; s != nil {
				totals, selves, counts = append(totals, s.total), append(selves, s.self), append(counts, int64(s.count))
				step.Peer = s.peer
			}
		}
		step.Normal, step.NormalSelf, step.NormalCount = median(totals), median(selves), int(median(counts))
		now := current[key]
		if now == nil {
			// a step only some of the calls take says nothing
			if len(totals)*10 >= len(normal)*8 {
				step.Status = view.TraceStepMissing
				missing = append(missing, step)
			}
			continue
		}
		step.Peer, step.Current, step.CurrentSelf, step.Count = now.peer, now.total, now.self, now.count
		if len(totals) == 0 {
			step.Status = view.TraceStepNew
			added = append(added, step)
			continue
		}
		if diff := now.self - step.NormalSelf; diff >= compareMinDiffMs && diff*5 >= step.NormalSelf {
			step.Status = view.TraceStepSlower
			slower = append(slower, step)
		}
	}
	add := func(steps []view.TraceCompareStep, max int, weight func(view.TraceCompareStep) int64) {
		sort.Slice(steps, func(i, j int) bool {
			if a, b := weight(steps[i]), weight(steps[j]); a != b {
				return a > b
			}
			return fmt.Sprint(steps[i]) < fmt.Sprint(steps[j])
		})
		if len(steps) > max {
			steps = steps[:max]
		}
		res.Steps = append(res.Steps, steps...)
	}
	add(slower, compareMaxSlower, func(s view.TraceCompareStep) int64 { return s.CurrentSelf - s.NormalSelf })
	add(added, compareMaxOther, func(s view.TraceCompareStep) int64 { return s.CurrentSelf })
	add(missing, compareMaxOther, func(s view.TraceCompareStep) int64 { return s.Normal })
	return res
}

// sumSteps adds up equal steps. The peer is not part of the key, it can be the address of any replica.
func sumSteps(spans []view.TraceSpan) map[stepKey]*stepSum {
	id := func(segment string, span int) string { return fmt.Sprintf("%s:%d", segment, span) }
	children := map[string][]*view.TraceSpan{}
	for i := range spans {
		span := &spans[i]
		if span.ParentSpanId >= 0 {
			parent := id(span.SegmentId, span.ParentSpanId)
			children[parent] = append(children[parent], span)
		} else if len(span.Refs) > 0 {
			parent := id(span.Refs[0].ParentSegmentId, span.Refs[0].ParentSpanId)
			children[parent] = append(children[parent], span)
		}
	}
	res := map[stepKey]*stepSum{}
	for i := range spans {
		span := &spans[i]
		name := span.EndpointName
		if name == "" {
			name = span.Peer
		}
		key := stepKey{span.ServiceCode, span.Type, name}
		sum := res[key]
		if sum == nil {
			sum = &stepSum{peer: span.Peer}
			res[key] = sum
		}
		sum.count++
		sum.total += span.EndTime - span.StartTime
		sum.self += selfTime(span, children[id(span.SegmentId, span.SpanId)])
	}
	return res
}

// selfTime leaves out the time in which a child was running
func selfTime(span *view.TraceSpan, children []*view.TraceSpan) int64 {
	sort.Slice(children, func(i, j int) bool { return children[i].StartTime < children[j].StartTime })
	self, covered := span.EndTime-span.StartTime, span.StartTime
	for _, child := range children {
		start, end := child.StartTime, child.EndTime
		if start < covered {
			start = covered
		}
		if end > span.EndTime {
			end = span.EndTime
		}
		if end > start {
			self -= end - start
			covered = end
		}
	}
	if self < 0 {
		return 0
	}
	return self
}

func median(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64{}, values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}
