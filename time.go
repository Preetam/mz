package mz

import "time"

var timeBuiltins = []builtin{
	{"time.format value layout [zone]", "Format an ISO date, RFC3339 timestamp or clock using a Go layout.", 2, 3, (*evaluator).formatTime},
	{"time.add-days date days", "Add signed calendar days to YYYY-MM-DD.", 2, 2, (*evaluator).addDays},
	{"time.days-between start end [zone]", "Signed calendar days between dates or timestamps, optionally in a common zone. Example: (time.days-between \"2024-02-28\" \"2024-03-01\") returns 2.", 2, 3, (*evaluator).daysBetween},
	{"time.seconds-between start end", "Elapsed seconds between timestamps or same-day clocks. Earlier ends are negative. Example: (time.seconds-between \"09:00\" \"10:30\") returns 5400.", 2, 2, (*evaluator).secondsBetween},
}

type timeKind int

const (
	dateOnly timeKind = iota
	clockOnly
	timestamp
)

// Parse with UTC explicitly. time.Parse can consult the local timezone
// when matching offsets, which would depend on the host environment.
func (ev *evaluator) parseTime(value any) (time.Time, timeKind) {
	s := ev.text(value)
	layout, kind := time.RFC3339Nano, timestamp
	switch {
	case len(s) == 10 && s[4] == '-':
		layout, kind = time.DateOnly, dateOnly
	case len(s) >= 5 && s[2] == ':':
		layout, kind = time.TimeOnly, clockOnly
		if len(s) == 5 {
			layout = "15:04"
		}
	}
	t, err := time.ParseInLocation(layout, s, time.UTC)
	if err != nil || kind == timestamp && !validTimestamp(s) {
		ev.fail("invalid time, expected YYYY-MM-DD, RFC3339 or HH:MM[:SS]")
	}
	return t, kind
}

// After Go checks the layout, reject its permissive extensions to RFC3339
// (one-digit hours, comma fractions, and offsets like +24:60).
func validTimestamp(s string) bool {
	if len(s) < 20 || s[13] != ':' || s[19] == ',' {
		return false
	}
	if s[len(s)-1] == 'Z' {
		return true
	}
	offset := s[len(s)-6:]
	return offset[1:3] < "24" && offset[4:] < "60"
}

// A date has no instant to convert. Only project timestamps into a zone.
func (ev *evaluator) inZone(t time.Time, kind timeKind, zone []any) time.Time {
	if len(zone) == 0 {
		return t
	}
	name := ev.text(zone[0])
	loc := ev.TimeZones[name]
	if name == "UTC" {
		loc = time.UTC
	}
	if loc == nil {
		ev.fail("unknown time zone %q", name)
	}
	if kind == timestamp {
		return t.In(loc)
	}
	return t
}

func (ev *evaluator) formatTime(a []any) any {
	t, kind := ev.parseTime(a[0])
	layout := ev.text(a[1])
	// Bound expansion before Go allocates the formatted text.
	if len(layout) > 256 {
		ev.fail("time layout exceeds 256 bytes")
	}
	return ev.str(ev.inZone(t, kind, a[2:]).Format(layout))
}

func (ev *evaluator) addDays(a []any) any {
	t, kind := ev.parseTime(a[0])
	if kind != dateOnly {
		ev.fail("expected YYYY-MM-DD")
	}
	n := ev.integerArg(a, 1)
	if n < -3660000 || n > 3660000 {
		ev.fail("date out of range")
	}
	t = t.AddDate(0, 0, int(n))
	if t.Year() < 0 || t.Year() > 9999 {
		ev.fail("date out of range")
	}
	return ev.str(t.Format(time.DateOnly))
}

func (ev *evaluator) daysBetween(a []any) any {
	// Compare date labels at UTC midnight so DST cannot change a day count.
	day := func(v any) int64 {
		t, kind := ev.parseTime(v)
		if kind == clockOnly {
			ev.fail("expected date or timestamp")
		}
		y, m, d := ev.inZone(t, kind, a[2:]).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
	}
	start := day(a[0])
	return day(a[1]) - start
}

func (ev *evaluator) secondsBetween(a []any) any {
	start, k := ev.parseTime(a[0])
	end, j := ev.parseTime(a[1])
	if k != j || k == dateOnly {
		ev.fail("expected two timestamps or two clock times")
	}
	// Sub saturates for intervals over about 292 years.
	return float64(end.Unix()-start.Unix()) + float64(end.Nanosecond()-start.Nanosecond())/1e9
}
