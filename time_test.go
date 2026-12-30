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
		`(time.add-days "2024-02-28" 1)`:                                                 "2024-02-29",
		`(time.add-days "2024-03-01" -1)`:                                                "2024-02-29",
		`(time.days-between "2024-03-01" "2024-02-28")`:                                  "-2",
		`(time.days-between "2025-03-09T00:00:00-05:00" "2025-03-10T00:00:00-04:00")`:    "1",
		`(time.seconds-between "2025-03-09T00:00:00-05:00" "2025-03-10T00:00:00-04:00")`: "82800",
		`(time.days-between "2025-03-09T04:30:00Z" "2025-03-09T05:30:00Z" "NY")`:         "1",
		`(time.format "2025-03-09T07:00:00Z" "15:04" "NY")`:                              "03:00",
		`(time.format "2024-02-29" "Monday")`:                                            "Thursday",
		`(time.format "14:30" "3:04 PM")`:                                                "2:30 PM",
		`(time.seconds-between "23:59" "00:00")`:                                         "-86340",
		`(time.seconds-between "00:00:00.25" "00:00:01")`:                                "0.75",
	} {
		check(t, s, src, want)
	}
	for _, src := range []string{
		`(time.format "2024-01-01T00:00:00+24:00" "15:04")`,
		`(time.add-days "2023-02-29" 1)`, `(time.add-days "9999-12-31" 1)`,
		`(time.days-between "2024-02-29" "2024-03-01" "Local")`,
		`(time.seconds-between "24:00" "00:00")`,
		`(time.seconds-between "12:00" "2020-01-01T12:00:00Z")`,
	} {
		if _, err := s.Eval(ctx, src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}
