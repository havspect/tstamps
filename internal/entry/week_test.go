package entry

import (
	"testing"
	"time"
)

func TestCurrentWeek(t *testing.T) {
	// Sunday evening in UTC is already Monday in Kiritimati.
	now := time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC)

	tests := []struct {
		name     string
		tz       string
		wantFrom string
	}{
		{"utc", "UTC", "2026-11-30"},
		{"ahead of utc", "Pacific/Kiritimati", "2026-12-07"},
		{"behind utc", "Pacific/Midway", "2026-11-30"},
		{"unknown zone falls back to utc", "Not/AZone", "2026-11-30"},
	}
	for _, tc := range tests {
		from, to := CurrentWeek(now, tc.tz)
		if got := from.Format(time.DateOnly); got != tc.wantFrom {
			t.Errorf("%s: from = %s, want %s", tc.name, got, tc.wantFrom)
		}
		if from.Location() != time.UTC || to.Location() != time.UTC {
			t.Errorf("%s: week bounds are not UTC dates", tc.name)
		}
		if to.Sub(from) != 7*24*time.Hour {
			t.Errorf("%s: week is %s long", tc.name, to.Sub(from))
		}
		if from.Weekday() != time.Monday {
			t.Errorf("%s: from %s is not a Monday", tc.name, from)
		}
	}
}
