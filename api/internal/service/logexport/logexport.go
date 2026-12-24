// Package logexport writes query results to a file, as plain text log lines, Excel or JSON lines.
package logexport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Format string

const (
	// FormatLog rebuilds the text lines a Java service prints to its console
	FormatLog Format = "log"
	// FormatExcel has one row per log and one column per field
	FormatExcel Format = "xlsx"
	// FormatJSON has one JSON object per line
	FormatJSON Format = "jsonl"
)

const (
	// MaxRows is the most logs a single export returns
	MaxRows = 10000

	// HeaderRows and HeaderTotal tell the page how many logs are in the file and how many matched
	HeaderRows  = "X-Export-Rows"
	HeaderTotal = "X-Export-Total"

	defaultRawField = "_raw_log_"
	timeLayout      = "2006-01-02 15:04:05.000"
)

var (
	timeFields    = []string{"@timestamp", "timestamp", "time", "ts", "datetime"}
	rowTimeFields = []string{"_time_nanosecond_", "_time_second_"}
	levelFields   = []string{"level", "severity", "lvl", "log_level"}
	threadFields  = []string{"thread_name", "thread", "threadName"}
	loggerFields  = []string{"logger_name", "logger", "loggerName"}
	traceFields   = []string{"traceId", "trace_id", "traceid", "tid", "TID"}
	messageFields = []string{"message", "msg"}
	stackFields   = []string{"stack_trace", "stacktrace", "stackTrace", "exception"}
	// written by the logstash encoder for machines, they say nothing the level does not
	noiseFields = []string{"@version", "level_value"}
)

func ParseFormat(s string) (Format, error) {
	switch f := Format(s); f {
	case FormatLog, FormatExcel, FormatJSON:
		return f, nil
	}
	return "", fmt.Errorf("unsupported export format %q", s)
}

func (f Format) contentType() string {
	switch f {
	case FormatExcel:
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case FormatJSON:
		return "application/x-ndjson; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}

// Send writes the logs, newest first as queried, as a file download.
// Nothing has been sent when it returns an error.
func Send(w http.ResponseWriter, format Format, logs []map[string]interface{}, rawField string, total uint64) error {
	body, err := render(format, logs, rawField)
	if err != nil {
		return err
	}
	if total < uint64(len(logs)) {
		total = uint64(len(logs))
	}
	h := w.Header()
	h.Set("Content-Type", format.contentType())
	h.Set("Content-Disposition", `attachment; filename="logs.`+string(format)+`"`)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set(HeaderRows, strconv.Itoa(len(logs)))
	h.Set(HeaderTotal, strconv.FormatUint(total, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}

func render(format Format, logs []map[string]interface{}, rawField string) ([]byte, error) {
	records := make([]record, 0, len(logs))
	for _, row := range logs {
		records = append(records, newRecord(row, rawField))
	}
	switch format {
	case FormatExcel:
		return renderExcel(records)
	case FormatJSON:
		return renderJSON(records)
	case FormatLog:
		return renderLog(records)
	}
	return nil, fmt.Errorf("unsupported export format %q", format)
}

// record is a log row and its raw log
type record struct {
	row      map[string]interface{}
	rawField string
	raw      string
	// fields of the raw log, nil when it is not a JSON object
	fields map[string]interface{}
}

func newRecord(row map[string]interface{}, rawField string) record {
	r := record{row: make(map[string]interface{}, len(row)), rawField: rawField}
	for k, v := range row {
		if !isEmpty(v) {
			r.row[k] = v
		}
	}
	if _, ok := r.row[rawField]; !ok || rawField == "" {
		r.rawField = defaultRawField
	}
	r.raw = text(r.row[r.rawField])
	if strings.HasPrefix(strings.TrimSpace(r.raw), "{") && json.Valid([]byte(r.raw)) {
		dec := json.NewDecoder(strings.NewReader(r.raw))
		// float64 would round long ids
		dec.UseNumber()
		if dec.Decode(&r.fields) != nil {
			r.fields = nil
		}
	}
	return r
}

// renderLog writes oldest first, like a log file
func renderLog(records []record) ([]byte, error) {
	var buf bytes.Buffer
	for i := len(records) - 1; i >= 0; i-- {
		buf.WriteString(strings.TrimRight(records[i].line(), "\r\n"))
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// line is the log as the common logback pattern prints it. Text logs are returned as collected,
// and so is JSON without a message or stack trace.
func (r record) line() string {
	fields, fromRow := r.fields, false
	if fields == nil {
		if r.raw != "" {
			return r.raw
		}
		fields, fromRow = r.row, true
	}
	message, stack := pick(fields, messageFields), pick(fields, stackFields)
	if message == "" && stack == "" {
		if !fromRow {
			return r.raw
		}
		b, _ := marshal(r.row)
		return string(b)
	}

	header := make([]string, 0, 8)
	if t := r.time(fields); t != "" {
		header = append(header, t)
	}
	if level := pick(fields, levelFields); level != "" {
		header = append(header, fmt.Sprintf("%-5s", level))
	}
	if thread := pick(fields, threadFields); thread != "" {
		header = append(header, "["+thread+"]")
	}
	if trace := pick(fields, traceFields); trace != "" {
		header = append(header, "["+trace+"]")
	}
	header = append(header, extras(fields, fromRow)...)
	if logger := pick(fields, loggerFields); logger != "" {
		header = append(header, logger)
	}

	line := message
	if len(header) > 0 {
		line = strings.Join(header, " ") + " - " + message
	}
	if stack != "" && !strings.Contains(message, strings.TrimSpace(stack)) {
		line = strings.TrimRight(line, "\r\n") + "\n" + stack
	}
	return line
}

func (r record) time(fields map[string]interface{}) string {
	if t := formatTime(pickValue(fields, timeFields)); t != "" {
		return t
	}
	return formatTime(pickValue(r.row, rowTimeFields))
}

// extras keeps the fields the pattern has no place for, such as MDC values
func extras(fields map[string]interface{}, fromRow bool) []string {
	res := make([]string, 0)
	for _, k := range sortedKeys(fields) {
		if isKnown(k) || isEmpty(fields[k]) || (fromRow && strings.HasPrefix(k, "_")) {
			continue
		}
		v := text(fields[k])
		if strings.ContainsAny(v, "\r\n") {
			v = strconv.Quote(v)
		}
		res = append(res, "["+k+"="+v+"]")
	}
	return res
}

func isKnown(field string) bool {
	for _, group := range [][]string{timeFields, levelFields, threadFields, loggerFields, traceFields, messageFields, stackFields, noiseFields} {
		if contains(group, field) {
			return true
		}
	}
	return false
}

func renderJSON(records []record) ([]byte, error) {
	var buf bytes.Buffer
	for _, r := range records {
		row := r.row
		if r.fields != nil {
			row = make(map[string]interface{}, len(r.row))
			for k, v := range r.row {
				row[k] = v
			}
			row[r.rawField] = json.RawMessage(r.raw)
		}
		b, err := marshal(row)
		if err != nil {
			return nil, err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// marshal is json.Marshal that leaves <, > and & readable
func marshal(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// isEmpty also covers the placeholder the v2 query uses for NULL
func isEmpty(v interface{}) bool {
	return v == nil || v == "" || v == "[NULL]"
}

func pickValue(fields map[string]interface{}, names []string) interface{} {
	for _, name := range names {
		if v, ok := fields[name]; ok && !isEmpty(v) {
			return v
		}
	}
	return nil
}

func pick(fields map[string]interface{}, names []string) string {
	return text(pickValue(fields, names))
}

func text(v interface{}) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case *string:
		if val == nil {
			return ""
		}
		return *val
	case json.Number:
		return val.String()
	case time.Time:
		return val.Local().Format(timeLayout)
	}
	if b, err := marshal(v); err == nil {
		return strings.Trim(string(b), `"`)
	}
	return fmt.Sprint(v)
}

// formatTime keeps the time zone the service logged with
func formatTime(v interface{}) string {
	s := text(v)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(timeLayout)
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	switch len(s) {
	case 10:
		return time.Unix(n, 0).Format(timeLayout)
	case 13:
		return time.UnixMilli(n).Format(timeLayout)
	case 16:
		return time.UnixMicro(n).Format(timeLayout)
	case 19:
		return time.Unix(0, n).Format(timeLayout)
	}
	return s
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
