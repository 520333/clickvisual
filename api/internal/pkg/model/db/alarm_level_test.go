package db

import "testing"

func TestAlarmLevelName(t *testing.T) {
	// the raw numbers are what existing rows contain, so they must not be renumbered
	for level, want := range map[int]string{2: "P1", 0: "P2", 1: "P3", 9: "P2"} {
		if got := (&Alarm{Level: level}).LevelName(); got != want {
			t.Errorf("level %d = %s, want %s", level, got, want)
		}
	}
}
