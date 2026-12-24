package pusher

import (
	"errors"
	"reflect"
	"testing"
)

func TestSendAllContinuesAfterFailure(t *testing.T) {
	boom := errors.New("boom")
	var called []int
	err := sendAll([]int{1, 2, 3}, func(id int) error {
		called = append(called, id)
		if id == 1 {
			return boom
		}
		return nil
	})
	if !reflect.DeepEqual(called, []int{1, 2, 3}) {
		t.Fatalf("called channels = %v", called)
	}
	if !errors.Is(err, boom) {
		t.Fatalf("failure not reported: %v", err)
	}
	if err = sendAll([]int{1}, func(int) error { return nil }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
