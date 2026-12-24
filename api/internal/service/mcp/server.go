// Package mcp implements the server side of the Model Context Protocol over Streamable HTTP.
// It is stateless and offers tools only, every answer is a single JSON object. Both the current
// revision and the older ones that start with an initialize handshake are served.
package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

const (
	modernVersion = "2026-07-28"
	latestLegacy  = "2025-11-25"

	codeParseError         = -32700
	codeInvalidRequest     = -32600
	codeMethodNotFound     = -32601
	codeInvalidParams      = -32602
	codeHeaderMismatch     = -32020
	codeUnsupportedVersion = -32022

	metaVersion    = "io.modelcontextprotocol/protocolVersion"
	metaServerInfo = "io.modelcontextprotocol/serverInfo"

	listTTLMs = 300000
)

var (
	supportedVersions = []string{modernVersion, latestLegacy, "2025-06-18", "2025-03-26"}
	legacyVersions    = map[string]bool{latestLegacy: true, "2025-06-18": true, "2025-03-26": true}
)

type Tool struct {
	Name        string                 `json:"name"`
	Title       string                 `json:"title,omitempty"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	Annotations map[string]interface{} `json:"annotations,omitempty"`
}

// CallFunc runs a tool. A failure the model can react to is a normal text with isError set.
type CallFunc func(name string, arguments json.RawMessage) (text string, isError bool)

type Server struct {
	Name         string
	Version      string
	Instructions string
	Tools        []Tool
}

// Response is written as it is, a nil Body means an empty response
type Response struct {
	Status int
	Body   interface{}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcParams struct {
	Meta            map[string]json.RawMessage `json:"_meta"`
	ProtocolVersion string                     `json:"protocolVersion"`
	Name            string                     `json:"name"`
	Arguments       json.RawMessage            `json:"arguments"`
}

func fail(status int, id json.RawMessage, code int, message string, data interface{}) Response {
	return Response{Status: status, Body: rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}}}
}

// Handle answers one POST request
func (s Server) Handle(header http.Header, body []byte, call CallFunc) Response {
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		if json.Valid(body) {
			return fail(http.StatusBadRequest, nil, codeInvalidRequest, "the body must be a single JSON-RPC request", nil)
		}
		return fail(http.StatusBadRequest, nil, codeParseError, "invalid JSON", nil)
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return fail(http.StatusBadRequest, nil, codeInvalidRequest, "invalid JSON-RPC request", nil)
	}
	if len(req.ID) == 0 {
		// notifications, the older revisions send notifications/initialized
		return Response{Status: http.StatusAccepted}
	}
	if !validID(req.ID) {
		return fail(http.StatusBadRequest, nil, codeInvalidRequest, "id must be a string or a number", nil)
	}
	var params rpcParams
	if len(req.Params) > 0 && json.Unmarshal(req.Params, &params) != nil {
		return fail(http.StatusBadRequest, req.ID, codeInvalidParams, "invalid params", nil)
	}

	headerVersion := header.Get("MCP-Protocol-Version")
	rawVersion, hasMeta := params.Meta[metaVersion]
	modern := hasMeta || (req.Method != "initialize" && headerVersion != "" && !legacyVersions[headerVersion])
	if modern {
		var version string
		_ = json.Unmarshal(rawVersion, &version)
		if resp, ok := checkModernRequest(header, req, params, headerVersion, version); !ok {
			return resp
		}
	}

	switch req.Method {
	case "initialize":
		if modern {
			break
		}
		version := params.ProtocolVersion
		if !legacyVersions[version] {
			version = latestLegacy
		}
		return s.result(req.ID, false, map[string]interface{}{
			"protocolVersion": version,
			"capabilities":    s.capabilities(),
			"serverInfo":      s.info(),
			"instructions":    s.Instructions,
		})
	case "ping":
		if modern {
			break
		}
		return s.result(req.ID, false, map[string]interface{}{})
	case "server/discover":
		return s.result(req.ID, true, map[string]interface{}{
			"supportedVersions": supportedVersions,
			"capabilities":      s.capabilities(),
			"instructions":      s.Instructions,
			"ttlMs":             listTTLMs,
			"cacheScope":        "private",
		})
	case "tools/list":
		result := map[string]interface{}{"tools": s.Tools}
		if modern {
			result["ttlMs"], result["cacheScope"] = listTTLMs, "private"
		}
		return s.result(req.ID, modern, result)
	case "tools/call":
		if !s.hasTool(params.Name) {
			return fail(statusFor(modern, http.StatusBadRequest), req.ID, codeInvalidParams, "Unknown tool: "+params.Name, nil)
		}
		text, isError := call(params.Name, params.Arguments)
		return s.result(req.ID, modern, map[string]interface{}{
			"content": []map[string]string{{"type": "text", "text": text}},
			"isError": isError,
		})
	}
	return fail(statusFor(modern, http.StatusNotFound), req.ID, codeMethodNotFound, "Method not found", nil)
}

// checkModernRequest makes sure the headers a proxy may act on say the same as the body
func checkModernRequest(header http.Header, req rpcRequest, params rpcParams, headerVersion, version string) (Response, bool) {
	mismatch := func(name string) (Response, bool) {
		return fail(http.StatusBadRequest, req.ID, codeHeaderMismatch, "Header mismatch: "+name+" is missing or does not match the body", nil), false
	}
	if headerVersion != version {
		return mismatch("MCP-Protocol-Version")
	}
	if version != modernVersion {
		return fail(http.StatusBadRequest, req.ID, codeUnsupportedVersion, "Unsupported protocol version", map[string]interface{}{
			"supported": supportedVersions, "requested": version,
		}), false
	}
	if header.Get("Mcp-Method") != req.Method {
		return mismatch("Mcp-Method")
	}
	if req.Method == "tools/call" {
		if name, ok := decodeHeaderValue(header.Get("Mcp-Name")); !ok || name != params.Name {
			return mismatch("Mcp-Name")
		}
	}
	return Response{}, true
}

func decodeHeaderValue(value string) (string, bool) {
	const prefix, suffix = "=?base64?", "?="
	if len(value) < len(prefix)+len(suffix) || !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, suffix) {
		return value, true
	}
	raw, err := base64.StdEncoding.DecodeString(value[len(prefix) : len(value)-len(suffix)])
	return string(raw), err == nil
}

// statusFor: before the current revision a JSON-RPC error always came with status 200
func statusFor(modern bool, status int) int {
	if modern {
		return status
	}
	return http.StatusOK
}

func validID(id json.RawMessage) bool {
	id = bytes.TrimSpace(id)
	return len(id) > 0 && (id[0] == '"' || id[0] == '-' || (id[0] >= '0' && id[0] <= '9'))
}

func (s Server) result(id json.RawMessage, modern bool, result map[string]interface{}) Response {
	if modern {
		result["resultType"] = "complete"
		result["_meta"] = map[string]interface{}{metaServerInfo: s.info()}
	}
	return Response{Status: http.StatusOK, Body: rpcResponse{JSONRPC: "2.0", ID: id, Result: result}}
}

func (s Server) info() map[string]string {
	return map[string]string{"name": s.Name, "version": s.Version}
}

func (s Server) capabilities() map[string]interface{} {
	return map[string]interface{}{"tools": map[string]interface{}{}}
}

func (s Server) hasTool(name string) bool {
	for _, tool := range s.Tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}
