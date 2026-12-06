package plan

import (
	"testing"
	"time"
)

func TestDefaultRange(t *testing.T) {
	tests := []struct {
		name     string
		now      time.Time
		tz       string
		wantFrom string
		wantTo   string
	}{
		{"utc", time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "UTC", "2027-01-01", "2027-02-01"},
		{"december rolls the year over", time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC), "UTC", "2027-01-01", "2027-02-01"},
		{"ahead of utc is already in the next month", time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC), "Pacific/Kiritimati", "2027-02-01", "2027-03-01"},
		{"behind utc has not reached it yet", time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC), "Pacific/Midway", "2027-01-01", "2027-02-01"},
		{"unknown zone falls back to utc", time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), "Not/AZone", "2027-01-01", "2027-02-01"},
	}
	for _, tc := range tests {
		from, to := DefaultRange(tc.now, tc.tz)
		if got := from.Format(time.DateOnly); got != tc.wantFrom {
			t.Errorf("%s: from = %s, want %s", tc.name, got, tc.wantFrom)
		}
		if got := to.Format(time.DateOnly); got != tc.wantTo {
			t.Errorf("%s: to = %s, want %s", tc.name, got, tc.wantTo)
		}
		if from.Location() != time.UTC || to.Location() != time.UTC {
			t.Errorf("%s: month bounds are not UTC dates", tc.name)
		}
		if from.Day() != 1 {
			t.Errorf("%s: from %s is not the first of a month", tc.name, from)
		}
		if want := from.AddDate(0, 1, 0); !to.Equal(want) {
			t.Errorf("%s: to = %s, want one month after %s", tc.name, to, from)
		}
	}
}
