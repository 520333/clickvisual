package event

import (
	"strings"
	"testing"

	db2 "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view2 "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func TestMarshalMetadataMasksCredentials(t *testing.T) {
	cases := []struct {
		name      string
		operation string
		meta      map[string]interface{}
	}{
		{"instance request", db2.OpnInstancesCreate, map[string]interface{}{"req": view2.ReqCreateInstance{Name: "keep-me", Dsn: "clickhouse://u:hunter2@host"}}},
		{"instance record", db2.OpnInstancesDelete, map[string]interface{}{"instanceInfo": db2.BaseInstance{Name: "keep-me", Dsn: "hunter2"}}},
		{"cluster request", db2.OpnClustersCreate, map[string]interface{}{"param": view2.ReqCreateCluster{Name: "keep-me", KubeConfig: "hunter2"}}},
		{"source update", db2.OpnBigDataSourceUpdate, map[string]interface{}{"ups": map[string]interface{}{"name": "keep-me", "password": "hunter2"}}},
		{"nested list", db2.OpnInstancesUpdate, map[string]interface{}{"list": []interface{}{map[string]interface{}{"name": "keep-me", "dsn": "hunter2"}}}},
		{"alarm channel", db2.OpnAlarmsChannelsCreate, map[string]interface{}{"req": db2.AlarmChannel{Name: "keep-me", Key: "hunter2"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := marshalMetadata(tc.operation, tc.meta)
			if strings.Contains(got, "hunter2") {
				t.Fatalf("credential leaked: %s", got)
			}
			if !strings.Contains(got, "keep-me") || !strings.Contains(got, redacted) {
				t.Fatalf("unexpected metadata: %s", got)
			}
		})
	}
}

func TestMarshalMetadataKeepsOrdinaryValues(t *testing.T) {
	got := marshalMetadata(db2.OpnViewsCreate, map[string]interface{}{"key": "ts", "id": int64(9007199254740993), "dsn": ""})
	if want := `{"dsn":"","id":9007199254740993,"key":"ts"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got = marshalMetadata(db2.OpnUserLogin, nil); got != "null" {
		t.Fatalf("nil metadata = %s", got)
	}
}
