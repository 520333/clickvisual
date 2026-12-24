package logexport

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

const errorLog = `{"@timestamp":"2026-01-02T10:21:33.123456789+08:00","@version":"1","message":"pay failed: path=/pay","logger_name":"com.demo.PayService","thread_name":"http-nio-8080-exec-3","level":"ERROR","level_value":40000,"stack_trace":"java.lang.IllegalStateException: closed\n\tat com.demo.PayService.pay(PayService.java:58)\nCaused by: java.net.SocketException: reset\n\t... 11 common frames omitted\n","traceId":"abc.1.2"}`

func row(raw string) map[string]interface{} {
	return map[string]interface{}{"_raw_log_": raw}
}

func logText(t *testing.T, rows ...map[string]interface{}) string {
	b, err := render(FormatLog, rows, "")
	require.NoError(t, err)
	return string(b)
}

func TestLogRebuildsJavaConsoleLine(t *testing.T) {
	require.Equal(t, "2026-01-02 10:21:33.123 ERROR [http-nio-8080-exec-3] [abc.1.2] com.demo.PayService - pay failed: path=/pay\n"+
		"java.lang.IllegalStateException: closed\n"+
		"\tat com.demo.PayService.pay(PayService.java:58)\n"+
		"Caused by: java.net.SocketException: reset\n"+
		"\t... 11 common frames omitted\n", logText(t, row(errorLog)))
}

func TestLogKeepsMultilineMessageAndMDC(t *testing.T) {
	got := logText(t, row(`{"@timestamp":"2026-01-02T10:21:33.5+08:00","message":"\n\n== Sql ==\nselect 1\n","logger_name":"com.demo.Sql","thread_name":"main","level":"INFO","userId":12345678901234567890}`))
	require.Equal(t, "2026-01-02 10:21:33.500 INFO  [main] [userId=12345678901234567890] com.demo.Sql - \n\n== Sql ==\nselect 1\n", got)
}

func TestLogKeepsWhatItCannotRebuildAndSortsOldestFirst(t *testing.T) {
	got := logText(t,
		map[string]interface{}{"level": "WARN", "msg": "columns only", "_pod_": "x"},
		row(`{"a":1}`),
		row(`{broken`),
		row("2026-01-02 plain text\n"),
	)
	require.Equal(t, "2026-01-02 plain text\n{broken\n{\"a\":1}\nWARN  - columns only\n", got)
}

func TestJSONHasOneObjectPerLine(t *testing.T) {
	b, err := render(FormatJSON, []map[string]interface{}{
		{"_raw_log_": `{"id":12345678901234567890,"m":"a<b"}`, "empty": "", "null": "[NULL]"},
		{"body": "plain", "n": 1},
	}, "body")
	require.NoError(t, err)
	require.Equal(t, "{\"_raw_log_\":{\"id\":12345678901234567890,\"m\":\"a<b\"}}\n{\"body\":\"plain\",\"n\":1}\n", string(b))
}

func TestExcelColumnsAndCells(t *testing.T) {
	long := strings.Repeat("中😀", 20000)
	b, err := render(FormatExcel, []map[string]interface{}{
		{"_raw_log_": errorLog, "_time_second_": "s", "_time_nanosecond_": "n", "app": "=1+1"},
		{"_raw_log_": `{"message":"m","order":12345678901234567890,"cost":12.5}`},
		{"_raw_log_": long},
	}, "")
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(b))
	require.NoError(t, err)
	rows, err := f.GetRows(excelSheet)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, []string{"_time_nanosecond_", "@timestamp", "level", "message", "stack_trace", "logger_name", "thread_name", "traceId",
		"@version", "app", "cost", "level_value", "order", "_raw_log_"}, rows[0])
	require.Equal(t, "=1+1", rows[1][9])
	formula, err := f.GetCellFormula(excelSheet, "J2")
	require.NoError(t, err)
	require.Empty(t, formula)
	require.Equal(t, "12.5", rows[2][10])
	require.Equal(t, "12345678901234567890", rows[2][12])
	last := rows[3][13]
	require.True(t, strings.HasSuffix(last, truncatedMark))
	require.NotContains(t, last, "\uFFFD")
}

func TestSend(t *testing.T) {
	w := httptest.NewRecorder()
	require.NoError(t, Send(w, FormatJSON, []map[string]interface{}{{"a": 1}}, "", 20000))
	require.Equal(t, "1", w.Header().Get(HeaderRows))
	require.Equal(t, "20000", w.Header().Get(HeaderTotal))
	require.True(t, json.Valid(bytes.TrimSpace(w.Body.Bytes())))

	_, err := ParseFormat("csv")
	require.Error(t, err)
}
