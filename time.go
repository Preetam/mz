package mz

import (
	"math"
	"time"
)

var timeBuiltins = []builtin{
	{"time.parse text [layout [zone]]", "Parse a time using RFC3339 or a Go layout. Local timestamps require a host location or explicit offset.", 1, 3, (*evaluator).readTime},
	{"time.format value layout [zone]", "Format a date, timestamp or clock with a Go layout such as 2006-01-02. Use IANA zones like Asia/Tokyo.", 2, 3, (*evaluator).formatTime},
	{"time.weekday value [zone]", "English weekday name for a date or timestamp.", 1, 2, (*evaluator).weekday},
	{"time.duration text", "Parse a Go duration such as 1h30m or -250ms into integer nanoseconds.", 1, 1, (*evaluator).duration},
	{"time.format-duration nanos", "Format nanoseconds as text, rounding to the nearest nanosecond.", 1, 1, (*evaluator).formatDuration},
	{"time.hours nanos", "Convert nanoseconds to fractional hours.", 1, 1, durationUnit(time.Hour)},
	{"time.minutes nanos", "Convert nanoseconds to fractional minutes.", 1, 1, durationUnit(time.Minute)},
	{"time.seconds nanos", "Convert nanoseconds to fractional seconds.", 1, 1, durationUnit(time.Second)},
	{"time.milliseconds nanos", "Convert nanoseconds to fractional milliseconds.", 1, 1, durationUnit(time.Millisecond)},
	{"time.microseconds nanos", "Convert nanoseconds to fractional microseconds.", 1, 1, durationUnit(time.Microsecond)},
	{"time.add value nanos [zone]", "Add integer nanoseconds to a timestamp or same-day clock.", 2, 3, (*evaluator).addTime},
	{"time.sub end start", "Return end minus start in nanoseconds for two timestamps or two same-day clocks.", 2, 2, (*evaluator).subTime},
	{"time.add-date value years months days [zone]", "Shift a date or timestamp by calendar units using Go AddDate normalization.", 4, 5, (*evaluator).addDate},
	{"time.days-between start end [zone]", "Count signed calendar days from start to end, ignoring time of day.", 2, 3, (*evaluator).daysBetween},
	{"time.unix timestamp", "Whole seconds since 1970-01-01T00:00:00Z, rounded down.", 1, 1, (*evaluator).unixSeconds},
	{"time.from-unix seconds", "Convert integer Unix seconds to a time.", 1, 1, (*evaluator).fromUnix},
}

type timeKind int

const (
	dateOnly timeKind = iota
	clockOnly
	timestamp
)

// Parse with UTC explicitly. time.Parse can consult the local timezone
// when matching offsets, which would depend on the host environment.
func (ev *evaluator) parseTime(value any, zone ...any) (time.Time, timeKind) {
	if t, ok := value.(time.Time); ok {
		if len(zone) > 0 {
			t = t.In(ev.location(zone, nil))
		}
		return t, timestamp
	}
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
	loc := ev.location(zone, ev.DefaultTimeLocation)
	if kind == timestamp {
		if err == nil && validTimestamp(s) {
			if loc != nil {
				t = t.In(loc)
			}
			return ev.checkedTime(t), timestamp
		}
		if len(s) >= 19 && s[13] == ':' && (len(s) == 19 || s[19] == '.') {
			wall, err := time.ParseInLocation("2006-01-02T15:04:05", s, time.UTC)
			if err == nil {
				return ev.resolveLocal(wall, loc), timestamp
			}
		}
		ev.fail("invalid timestamp, expected YYYY-MM-DDTHH:MM:SS with optional UTC offset")
	}
	if err != nil {
		ev.fail("invalid time, expected YYYY-MM-DD, RFC3339 or HH:MM[:SS]")
	}
	return t, kind
}

// A numeric offset fixes the instant. Attach the host's location so later
// calendar operations also know about transitions beyond that instant.
func (ev *evaluator) defaultTime(t time.Time) time.Time {
	if ev.DefaultTimeLocation != nil {
		t = t.In(ev.DefaultTimeLocation)
	}
	return ev.checkedTime(t)
}

// wall holds the requested local fields in UTC. Go's Date silently chooses
// one side of a transition. Check that the local fields exist and that
// neither adjacent offset gives a second instant with the same fields.
func (ev *evaluator) resolveLocal(wall time.Time, loc *time.Location) time.Time {
	if loc == nil {
		ev.fail("missing UTC offset, supply Z or a numeric offset such as -07:00")
	}
	t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), wall.Nanosecond(), loc)
	_, offset := t.Zone()
	if !t.Add(time.Duration(offset) * time.Second).Equal(wall) {
		ev.fail("nonexistent local time in %s, use a timestamp with an explicit UTC offset", loc)
	}
	start, end := t.ZoneBounds()
	for _, boundary := range []time.Time{start.Add(-time.Nanosecond), end} {
		_, other := boundary.Zone()
		if other == offset {
			continue
		}
		candidate := wall.Add(-time.Duration(other) * time.Second).In(loc)
		if _, actual := candidate.Zone(); actual == other {
			ev.fail("ambiguous local time in %s, supply an explicit UTC offset", loc)
		}
	}
	return ev.checkedTime(t)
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

// A fixed offset carries no rules for future daylight saving transitions.
func (ev *evaluator) location(zone []any, fallback *time.Location) *time.Location {
	if len(zone) == 0 {
		return fallback
	}
	name := ev.text(zone[0])
	if name == "" || name == "Local" {
		ev.fail("expected UTC or an IANA time zone name")
	}
	// Reports commonly format every row in one zone. Avoid repeated disk
	// lookups without retaining an unbounded cache across evaluations.
	if ev.lastZone != nil && ev.lastZone.String() == name {
		return ev.lastZone
	}
	ev.tick(64)
	loc, err := time.LoadLocation(name)
	if err != nil {
		ev.fail("unknown time zone %q", name)
	}
	ev.lastZone = loc
	return loc
}

func (ev *evaluator) instant(value any) time.Time {
	t, k := ev.parseTime(value)
	if k != timestamp {
		ev.fail("expected time or RFC3339 timestamp")
	}
	return t
}

// Every timestamp we produce must round-trip through the same parser.
func (ev *evaluator) checkedTime(t time.Time) time.Time {
	_, offset := t.Zone()
	if t.Year() < 0 || t.Year() > 9999 || offset%60 != 0 || offset <= -86400 || offset >= 86400 {
		ev.fail("timestamp outside RFC3339 range")
	}
	return t
}

func (ev *evaluator) layout(v any) string {
	layout := ev.text(v)
	if len(layout) > 256 {
		ev.fail("time layout exceeds 256 bytes")
	}
	return layout
}

// A layout without an offset gives different instants in two fixed zones.
// This lets Go interpret layouts without duplicating its layout grammar.
var probeLocation = time.FixedZone("", 3600)

func (ev *evaluator) readTime(a []any) any {
	if len(a) == 1 {
		return ev.instant(a[0])
	}
	text, layout := ev.text(a[0]), ev.layout(a[1])
	loc := ev.location(a[2:], ev.DefaultTimeLocation)
	wall, err := time.ParseInLocation(layout, text, time.UTC)
	if err != nil {
		ev.fail("time does not match layout %q", layout)
	}
	// A bare clock has no date for selecting the host's UTC offset.
	if len(a) == 2 && (layout == time.TimeOnly || layout == "15:04") {
		return wall
	}
	if loc == nil && layout == time.DateOnly {
		return wall
	}
	probe, err := time.ParseInLocation(layout, text, probeLocation)
	if err == nil && !wall.Equal(probe) {
		return ev.resolveLocal(wall, loc)
	}
	// Go fabricates a zero-offset location for unknown abbreviations.
	// Never let that silently turn a local clock into a UTC instant.
	abbreviation, _ := wall.Zone()
	if loc == nil {
		if abbreviation != "" && abbreviation != "UTC" {
			ev.fail("unresolved zone %q, supply an IANA zone or numeric offset", abbreviation)
		}
		return ev.checkedTime(wall)
	}
	// Resolve abbreviations using the requested location's rules.
	t, err := time.ParseInLocation(layout, text, loc)
	if err != nil {
		ev.fail("time does not match layout %q", layout)
	}
	t = t.In(loc)
	if actual, _ := t.Zone(); abbreviation != "" && abbreviation != "UTC" && abbreviation != actual {
		ev.fail("zone %q does not match %s at this time", abbreviation, loc)
	}
	return ev.checkedTime(t)
}

func (ev *evaluator) formatTime(a []any) any {
	t, _ := ev.parseTime(a[0], a[2:]...)
	return ev.str(t.Format(ev.layout(a[1])))
}

func (ev *evaluator) duration(a []any) any {
	d, err := time.ParseDuration(ev.text(a[0]))
	if err != nil {
		ev.fail("invalid duration, expected e.g. 1h30m or -250ms")
	}
	return int64(d)
}

func (ev *evaluator) formatDuration(a []any) any {
	n := a[0]
	if f, ok := n.(float64); ok {
		n = math.Round(f)
	}
	return ev.str(time.Duration(ev.integer(n)).String())
}

func (ev *evaluator) weekday(a []any) any {
	t, k := ev.parseTime(a[0], a[1:]...)
	if k == clockOnly {
		ev.fail("weekday requires a date or timestamp")
	}
	return ev.str(t.Weekday().String())
}

func durationUnit(unit time.Duration) func(*evaluator, []any) any {
	return func(ev *evaluator, a []any) any {
		if !numeric(a[0]) {
			ev.badArgument(1, "number", a[0])
		}
		return ev.real(a[0]) / float64(unit)
	}
}

func (ev *evaluator) addTime(a []any) any {
	t, k := ev.parseTime(a[0], a[2:]...)
	if k == dateOnly {
		ev.fail("use time.add-date for calendar dates")
	}
	end := t.Add(time.Duration(ev.integerArg(a, 1)))
	if k == clockOnly {
		if len(a) > 2 {
			ev.fail("use a timestamp for time zone conversion")
		}
		if !end.Truncate(24 * time.Hour).Equal(t.Truncate(24 * time.Hour)) {
			ev.fail("clock crosses midnight, use a timestamp")
		}
		layout := "15:04"
		if end.Second() != 0 || end.Nanosecond() != 0 {
			layout = "15:04:05.999999999"
		}
		return ev.str(end.Format(layout))
	}
	return ev.checkedTime(end)
}

func (ev *evaluator) subTime(a []any) any {
	end, endKind := ev.parseTime(a[0])
	start, startKind := ev.parseTime(a[1])
	if endKind != startKind || endKind == dateOnly {
		ev.fail("expected two timestamps or two clock times")
	}
	d := end.Sub(start)
	// Go saturates durations longer than about 292 years.
	if !start.Add(d).Equal(end) {
		ev.fail("duration out of range")
	}
	return int64(d)
}

func (ev *evaluator) unixSeconds(a []any) any {
	return ev.instant(a[0]).Unix()
}

func (ev *evaluator) fromUnix(a []any) any {
	seconds := ev.integerArg(a, 0)
	if seconds < -62167219200 || seconds > 253402300799 {
		ev.fail("Unix seconds outside years 0000–9999")
	}
	return ev.defaultTime(time.Unix(seconds, 0).UTC())
}

func (ev *evaluator) addDate(a []any) any {
	t, k := ev.parseTime(a[0], a[4:]...)
	if k == clockOnly {
		ev.fail("expected date or timestamp")
	}
	// Bound components before converting to int, including on 32-bit hosts.
	component := func(i int, limit int64) int {
		n := ev.integerArg(a, i)
		if n < -limit || n > limit {
			ev.fail("calendar offset out of range")
		}
		return int(n)
	}
	t = t.AddDate(component(1, 10000), component(2, 120000), component(3, 3660000))
	if k == timestamp {
		return ev.checkedTime(t)
	}
	if t.Year() < 0 || t.Year() > 9999 {
		ev.fail("date out of range")
	}
	return ev.str(t.Format(time.DateOnly))
}

func (ev *evaluator) daysBetween(a []any) any {
	// Compare date labels at UTC midnight so DST cannot change a day count.
	day := func(v any) int64 {
		t, kind := ev.parseTime(v, a[2:]...)
		if kind == clockOnly {
			ev.fail("expected date or timestamp")
		}
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
	}
	start := day(a[0])
	return day(a[1]) - start
}
