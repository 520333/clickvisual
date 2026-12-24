package ai

import (
	"encoding/json"
	"strings"
)

const defaultRawColumn = "_raw_log_"

func rawColumn(log map[string]interface{}, rawField string) string {
	for _, name := range []string{rawField, defaultRawColumn} {
		if value, ok := log[name].(string); ok && name != "" && value != "" {
			return name
		}
	}
	return ""
}

// expandLog adds the fields of a JSON raw log, for libraries where level, message or stack trace
// have no column of their own. The log itself is not changed.
func expandLog(log map[string]interface{}, rawField string) map[string]interface{} {
	raw, _ := log[rawColumn(log, rawField)].(string)
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return log
	}
	fields := map[string]interface{}{}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&fields) != nil {
		return log
	}
	for name, value := range log {
		if value != nil && value != "" {
			fields[name] = value
		}
	}
	return fields
}
