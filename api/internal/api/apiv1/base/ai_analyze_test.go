package base

import (
	"reflect"
	"testing"
	"time"
)

func TestHistorySpans(t *testing.T) {
	for limit, want := range map[int64][]time.Duration{
		0:   {historyLongSpan, historyShortSpan},
		720: {historyLongSpan, historyShortSpan},
		48:  {47 * time.Hour, historyShortSpan},
		24:  {23 * time.Hour},
		1:   {},
	} {
		if got := historySpans(limit); !reflect.DeepEqual(got, want) {
			t.Errorf("limit %d: %v", limit, got)
		}
	}
}
