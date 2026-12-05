package entry

import "time"

// CurrentWeek returns the ISO week that contains now in tz, as UTC dates:
// from is its Monday, to the Monday after it. It is the range a read defaults
// to when the caller names none. An unknown zone falls back to UTC, so a bad
// profile value cannot fail a read.
func CurrentWeek(now time.Time, tz string) (from, to time.Time) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	monday := time.Date(local.Year(), local.Month(), local.Day()-((int(local.Weekday())+6)%7), 0, 0, 0, 0, loc)
	y, m, d := monday.Date()
	ny, nm, nd := monday.AddDate(0, 0, 7).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.Date(ny, nm, nd, 0, 0, 0, 0, time.UTC)
}
