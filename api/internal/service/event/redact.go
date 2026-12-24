package event

import (
	"bytes"
	"encoding/json"
	"strings"

	db2 "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
)

const redacted = "***"

// sensitiveFields are JSON field names (lower case) whose values must never be stored in an event
var sensitiveFields = map[string]bool{
	"dsn":        true,
	"password":   true,
	"secret":     true,
	"kubeconfig": true,
}

// marshalMetadata encodes the event metadata with credentials masked
func marshalMetadata(operation string, metaData map[string]interface{}) string {
	raw, err := json.Marshal(metaData)
	if err != nil {
		return ""
	}
	var data interface{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // keep large integers intact
	if err = decoder.Decode(&data); err != nil {
		return ""
	}
	// the "key" of an alarm channel is its webhook address or credentials, elsewhere it is an ordinary field
	maskKey := operation == db2.OpnAlarmsChannelsCreate ||
		operation == db2.OpnAlarmsChannelsUpdate ||
		operation == db2.OpnAlarmsChannelsDelete
	redact(data, maskKey)
	res, _ := json.Marshal(data)
	return string(res)
}

func redact(data interface{}, maskKey bool) {
	switch v := data.(type) {
	case map[string]interface{}:
		for name, value := range v {
			field := strings.ToLower(name)
			if sensitiveFields[field] || (maskKey && field == "key") {
				if value != nil && value != "" {
					v[name] = redacted
				}
				continue
			}
			redact(value, maskKey)
		}
	case []interface{}:
		for _, item := range v {
			redact(item, maskKey)
		}
	}
}
