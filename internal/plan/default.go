package plan

import "time"

// DefaultRange returns the board a read shows when the caller names no dates:
// the whole month after the one that contains now, in tz, as UTC dates. It is
// the one answer to what "no dates" means, so every transport shows the same
// board. An unknown zone falls back to UTC, so a bad profile value cannot fail
// a read.
func DefaultRange(now time.Time, tz string) (from, to time.Time) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}
