package mz

import (
	"testing"
	"time"
	_ "time/tzdata" // Keep named-zone tests portable without adding data to the runtime.
)

func TestCalendarAndClock(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	zones := map[string]*time.Location{"NY": ny}
	s := New(Config{TimeZones: zones}).NewSession()
	defer s.Close()
	delete(zones, "NY")
	for src, want := range map[string]string{
		`(-> "Mar 8 2025 12:00" (time.parse "Jan 2 2006 15:04" "NY") (time.add-date 0 0 1 "NY"))`: "2025-03-09T12:00:00-04:00",
		`(time.add "2025-03-08T12:00:00-05:00" (time.duration "24h") "NY")`:                       "2025-03-09T13:00:00-04:00",
		`(time.add-date "2024-01-31" 0 1 0)`:                                                      "2024-03-02",
		`(time.add-date "2024-02-29" 1 0 0)`:                                                      "2025-03-01",
		`(time.add "1970-01-01T00:00:00Z" -1)`:                                                    "1969-12-31T23:59:59.999999999Z",
		`(time.sub "2025-01-01T01:00:00+01:00" "2025-01-01T00:00:00Z")`:                           "0",
		`(/ (time.sub "12:30" "09:00") (time.duration "1h"))`:                                     "3.5",
		`(time.unix "1969-12-31T23:59:59.9Z")`:                                                    "-1",
		`(-> 1700000000 (time.from-unix) (time.unix))`:                                            "1700000000",
		`(time.duration "-1h30m")`:                                                                "-5400000000000",
		`(time.add-date "2024-02-28" 0 0 1)`:                                                      "2024-02-29",
		`(time.add-date "2024-03-01" 0 0 -1)`:                                                     "2024-02-29",
		`(time.days-between "2024-03-01" "2024-02-28")`:                                           "-2",
		`(time.days-between "2025-03-09T00:00:00-05:00" "2025-03-10T00:00:00-04:00")`:             "1",
		`(time.sub "2025-03-10T00:00:00-04:00" "2025-03-09T00:00:00-05:00")`:                      "82800000000000",
		`(time.days-between "2025-03-09T04:30:00Z" "2025-03-09T05:30:00Z" "NY")`:                  "1",
		`(time.format "2025-03-09T07:00:00Z" "15:04" "NY")`:                                       "03:00",
		`(time.format "2024-02-29" "Monday")`:                                                     "Thursday",
		`(time.format "14:30" "3:04 PM")`:                                                         "2:30 PM",
		`(time.sub "00:00" "23:59")`:                                                              "-86340000000000",
		`(time.sub "00:00:01" "00:00:00.25")`:                                                     "750000000",
	} {
		check(t, s, src, want)
	}
	for _, src := range []string{
		`(time.sub "2400-01-01T00:00:00Z" "1900-01-01T00:00:00Z")`,
		`(time.parse "Feb 30" "Jan 2")`,
		`(time.from-unix 253402300800)`,
		`(time.duration "1d")`,
		`(time.add "9999-12-31T23:59:59Z" (time.duration "1s"))`,
		`(time.add-date "2000-01-01" 9223372036854775807 0 0)`,
		`(time.format "2024-01-01T00:00:00+24:00" "15:04")`,
		`(time.add-date "2023-02-29" 0 0 1)`, `(time.add-date "9999-12-31" 0 0 1)`,
		`(time.days-between "2024-02-29" "2024-03-01" "Local")`,
		`(time.sub "00:00" "24:00")`,
		`(time.sub "2020-01-01T12:00:00Z" "12:00")`,
	} {
		if _, err := s.Eval(ctx, src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}
