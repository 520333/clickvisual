package mcp

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testServer = Server{Name: "test", Version: "1", Instructions: "hi", Tools: []Tool{{Name: "echo", InputSchema: map[string]interface{}{"type": "object"}}}}

func handle(t *testing.T, header map[string]string, body string) (int, map[string]interface{}) {
	t.Helper()
	h := http.Header{}
	for k, v := range header {
		h.Set(k, v)
	}
	resp := testServer.Handle(h, []byte(body), func(name string, arguments json.RawMessage) (string, bool) {
		return name + string(arguments), false
	})
	if resp.Body == nil {
		return resp.Status, nil
	}
	raw, err := json.Marshal(resp.Body)
	require.NoError(t, err)
	res := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(raw, &res))
	return resp.Status, res
}

func modernBody(method, extra string) string {
	return `{"jsonrpc":"2.0","id":"a","method":"` + method + `","params":{` + extra + `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
}

func errorCode(res map[string]interface{}) float64 {
	if e, ok := res["error"].(map[string]interface{}); ok {
		return e["code"].(float64)
	}
	return 0
}

func TestLegacyHandshake(t *testing.T) {
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2024-11-05": "2025-11-25", "2026-07-28": "2025-11-25"} {
		status, res := handle(t, nil, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"`+asked+`","capabilities":{}}}`)
		assert.Equal(t, 200, status)
		assert.EqualValues(t, 0, res["id"])
		assert.Equal(t, want, res["result"].(map[string]interface{})["protocolVersion"])
	}
	status, res := handle(t, nil, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	assert.Equal(t, 202, status)
	assert.Nil(t, res)

	header := map[string]string{"MCP-Protocol-Version": "2025-11-25"}
	_, res = handle(t, header, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	assert.Len(t, res["result"].(map[string]interface{})["tools"], 1)
	assert.NotContains(t, res["result"], "resultType")
	_, res = handle(t, header, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	assert.Contains(t, res, "result")
	_, res = handle(t, header, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"a":1}}}`)
	content := res["result"].(map[string]interface{})["content"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, `echo{"a":1}`, content["text"])
	status, res = handle(t, header, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"drop"}}`)
	assert.Equal(t, 200, status)
	assert.EqualValues(t, -32602, errorCode(res))
}

func TestModernRequests(t *testing.T) {
	header := func(method, name string) map[string]string {
		return map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method, "Mcp-Name": name}
	}
	status, res := handle(t, header("server/discover", ""), modernBody("server/discover", ""))
	assert.Equal(t, 200, status)
	result := res["result"].(map[string]interface{})
	assert.Equal(t, "complete", result["resultType"])
	assert.Contains(t, result["supportedVersions"], "2026-07-28")
	assert.Contains(t, result, "ttlMs")

	call := modernBody("tools/call", `"name":"echo","arguments":{},`)
	for _, name := range []string{"echo", "=?base64?ZWNobw==?="} {
		status, res = handle(t, header("tools/call", name), call)
		assert.Equal(t, 200, status)
		assert.Equal(t, "complete", res["result"].(map[string]interface{})["resultType"])
	}
	for _, h := range []map[string]string{
		header("tools/call", "other"), header("tools/call", ""), header("tools/list", "echo"), header("tools/call", "=?base64?*?="),
		{"Mcp-Method": "tools/call", "Mcp-Name": "echo"},
		{"MCP-Protocol-Version": "2025-11-25", "Mcp-Method": "tools/call", "Mcp-Name": "echo"},
	} {
		status, res = handle(t, h, call)
		assert.Equal(t, 400, status, "%v", h)
		assert.EqualValues(t, -32020, errorCode(res), "%v", h)
	}
	status, res = handle(t, header("nope", ""), modernBody("nope", ""))
	assert.Equal(t, 404, status)
	assert.EqualValues(t, -32601, errorCode(res))

	status, res = handle(t, map[string]string{"MCP-Protocol-Version": "1900-01-01", "Mcp-Method": "tools/list"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01"}}}`)
	assert.Equal(t, 400, status)
	assert.EqualValues(t, -32022, errorCode(res))
}

func TestInvalidRequests(t *testing.T) {
	for body, code := range map[string]float64{
		`{`:  -32700,
		`[]`: -32600,
		`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`:            -32600,
		`{"id":1,"method":"ping"}`:                              -32600,
		`{"jsonrpc":"2.0","id":1,"result":{}}`:                  -32600,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`:           -32600,
		`{"jsonrpc":"2.0","id":{},"method":"ping"}`:             -32600,
		`{"jsonrpc":"2.0","id":1,"method":"ping","params":"x"}`: -32602,
	} {
		status, res := handle(t, nil, body)
		assert.Equal(t, 400, status, body)
		assert.Equal(t, code, errorCode(res), body)
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	assert.True(t, l.Allow(1))
	assert.True(t, l.Allow(1))
	assert.False(t, l.Allow(1))
	assert.True(t, l.Allow(2))
	now = now.Add(time.Minute)
	assert.True(t, l.Allow(1))
}
