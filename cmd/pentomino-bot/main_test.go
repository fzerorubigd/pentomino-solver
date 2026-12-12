package main

import (
	"testing"
	"time"
)

func TestNextMidnightIsTheStartOfTheNextLocalDay(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 12, 10, 0, 0, 0, berlin), time.Date(2026, 12, 13, 0, 0, 0, 0, berlin)},
		{time.Date(2026, 12, 31, 23, 59, 59, 0, berlin), time.Date(2027, 1, 1, 0, 0, 0, 0, berlin)},
		{time.Date(2026, 12, 13, 0, 0, 0, 0, berlin), time.Date(2026, 12, 14, 0, 0, 0, 0, berlin)},
		// The night the clocks go forward, the day is 23 hours long.
		{time.Date(2027, 3, 28, 1, 0, 0, 0, berlin), time.Date(2027, 3, 29, 0, 0, 0, 0, berlin)},
	}
	for _, tc := range cases {
		if got := nextMidnight(tc.now); !got.Equal(tc.want) {
			t.Errorf("nextMidnight(%s) = %s, want %s", tc.now, got, tc.want)
		}
	}
}
