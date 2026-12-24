package ai

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	signatureMinRunes = 4
	signatureMaxRunes = 60
	historyTimeLayout = "2006-01-02 15:04:05"
)

var (
	exceptionPattern = regexp.MustCompile(`(?:[\w$]+\.)+[\w$]*(?:Exception|Error)\b`)
	warnPattern      = regexp.MustCompile(`(?i)warn`)
	// what differs between two logs of the same problem: values, ids, numbers and quoted text.
	// Characters JSON may escape split too, because the raw log can be JSON text.
	variablePattern = regexp.MustCompile("=[^\\s,;，；]+|[A-Za-z0-9_.\\-:/]*[0-9][A-Za-z0-9_.\\-:/]*|[\"'`“”‘’][^\"'`“”‘’]*[\"'`“”‘’]|[\"'`\\\\<>&\\x00-\\x1f]+")

	historyLoggerFields   = []string{"logger_name", "logger", "loggerName"}
	historyInstanceFields = []string{"_pod_name_", "pod_name", "hostname", "host", "_node_ip_"}
)

// HistoryQuery describes the logs that report the same problem as the analysed one
type HistoryQuery struct {
	Time     string   // time of the log it was built from
	Column   string   // column to search
	Contains []string // texts a similar log has in that column
	GroupBy  []string // columns that tell the service and the instance
}

// SimilarLogs picks the log worth comparing with the past: the selected one when it is an error,
// otherwise the first error, otherwise the selected warning.
func SimilarLogs(input AnalyzeInput) (HistoryQuery, bool) {
	var firstError, target map[string]interface{}
	for _, log := range input.Logs {
		isError := isErrorLog(expandLog(log, input.RawField))
		if input.IsTarget != nil && input.IsTarget(log) {
			if isError {
				return similarTo(log, input.RawField)
			}
			target = log
		}
		if isError && firstError == nil {
			firstError = log
		}
	}
	if firstError != nil {
		return similarTo(firstError, input.RawField)
	}
	if target != nil && warnPattern.MatchString(firstField(expandLog(target, input.RawField), analyzeLevelFields)) {
		return similarTo(target, input.RawField)
	}
	return HistoryQuery{}, false
}

func similarTo(log map[string]interface{}, rawField string) (HistoryQuery, bool) {
	q := HistoryQuery{Time: LogTime(log), Column: rawColumn(log, rawField)}
	if q.Column == "" {
		for _, name := range analyzeMessageFields {
			if value, ok := log[name].(string); ok && value != "" {
				q.Column = name
				break
			}
		}
	}
	content, _ := log[q.Column].(string)
	if content == "" {
		return q, false
	}
	// only texts that are really in the column, so that the log itself always matches
	add := func(text string) bool {
		if text == "" || !strings.Contains(content, text) {
			return false
		}
		for _, have := range q.Contains {
			if strings.Contains(have, text) {
				return true
			}
		}
		q.Contains = append(q.Contains, text)
		return true
	}
	fields := expandLog(log, rawField)
	message, _, _ := strings.Cut(LogMessage(fields), "\n\tat ")
	found := add(constantText(message))
	stack := firstField(fields, analyzeStackFields)
	if stack == "" {
		stack = LogMessage(fields)
	}
	if add(exceptionPattern.FindString(limitBytes(stack, analyzeRawBytes))) {
		found = true
	}
	if !found {
		return q, false
	}
	add(firstField(fields, historyLoggerFields))
	for _, names := range [][]string{analyzeServiceFields, historyInstanceFields} {
		for _, name := range names {
			if value, ok := log[name].(string); ok && value != "" && !containsText(q.GroupBy, name) {
				q.GroupBy = append(q.GroupBy, name)
				break
			}
		}
	}
	return q, true
}

// constantText is the longest part of a message that does not look like a value
func constantText(message string) string {
	best, size := "", 0
	for _, part := range variablePattern.Split(limitBytes(message, analyzeRawBytes), -1) {
		part = strings.TrimSpace(part)
		if n := utf8.RuneCountInString(part); n > size {
			best, size = part, n
		}
	}
	if size < signatureMinRunes {
		return ""
	}
	if size > signatureMaxRunes {
		best = strings.TrimSpace(string([]rune(best)[:signatureMaxRunes]))
	}
	return best
}

func historyText(h *view.LogHistory, redact *redactor) string {
	if h == nil {
		return ""
	}
	at := func(sec int64) string { return time.Unix(sec, 0).Format(historyTimeLayout) }
	var b strings.Builder
	b.WriteString("\n## 同类日志的历史统计\n")
	fmt.Fprintf(&b, "相似条件：同时包含 %s\n", redact.text(limitBytes(strings.Join(h.Contains, " | "), 400)))
	fmt.Fprintf(&b, "统计范围：%s 到 %s，共 %d 条\n", at(h.Start), at(h.End), h.Total)
	fmt.Fprintf(&b, "范围内最早一条：%s；最近一条：%s\n", at(h.First), at(h.Last))
	fmt.Fprintf(&b, "该日志之前 1 小时：%d 条；前 24 小时：%d 条", h.LastHour, h.LastDay)
	if h.HasYesterday {
		fmt.Fprintf(&b, "；昨天同一小时：%d 条", h.Yesterday)
	}
	fmt.Fprintf(&b, "；该日志之后到统计结束：%d 条\n", h.After)
	for _, group := range h.Groups {
		items := make([]string, 0, len(group.Items))
		for _, item := range group.Items {
			items = append(items, fmt.Sprintf("%s=%d", redact.text(limitBytes(item.Value, 100)), item.Count))
		}
		fmt.Fprintf(&b, "按 %s 分布（前 24 小时及之后）：%s\n", group.Field, strings.Join(items, "，"))
	}
	return b.String()
}

// redactHistory is what the page shows, values may contain personal data like any other log text
func redactHistory(h *view.LogHistory, redact *redactor) *view.LogHistory {
	if h == nil {
		return nil
	}
	res := *h
	res.Contains = make([]string, 0, len(h.Contains))
	for _, text := range h.Contains {
		res.Contains = append(res.Contains, redact.text(text))
	}
	res.Groups = make([]view.LogHistoryGroup, 0, len(h.Groups))
	for _, group := range h.Groups {
		items := make([]view.LogHistoryItem, 0, len(group.Items))
		for _, item := range group.Items {
			items = append(items, view.LogHistoryItem{Value: redact.text(item.Value), Count: item.Count})
		}
		res.Groups = append(res.Groups, view.LogHistoryGroup{Field: group.Field, Items: items})
	}
	return &res
}

func containsText(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
