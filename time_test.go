package mz

import (
	"context"
	"strings"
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
		`(-> "Mar 8 2025 12:00" (time.parse "Jan 2 2006 15:04" "NY") (time.add-date 0 0 1))`: "2025-03-09T12:00:00-04:00",
		`(time.add "2025-03-08T12:00:00-05:00" (time.duration "24h") "NY")`:                  "2025-03-09T13:00:00-04:00",
		`(time.add-date "2024-01-31" 0 1 0)`:                                                 "2024-03-02",
		`(time.add-date "2024-02-29" 1 0 0)`:                                                 "2025-03-01",
		`(time.add "1970-01-01T00:00:00Z" (time.duration "-1ns"))`:                           "1969-12-31T23:59:59.999999999Z",
		`(time.sub "2025-01-01T01:00:00+01:00" "2025-01-01T00:00:00Z")`:                      "0",
		`(time.hours (time.sub "12:30" "09:00"))`:                                            "3.5",
		`(time.unix "1969-12-31T23:59:59.9Z")`:                                               "-1",
		`(-> 1700000000 (time.from-unix) (time.unix))`:                                       "1700000000",
		`(time.duration "-1h30m")`:                                                           "-5400000000000",
		`(time.add-date "2024-02-28" 0 0 1)`:                                                 "2024-02-29",
		`(time.add-date "2024-03-01" 0 0 -1)`:                                                "2024-02-29",
		`(time.days-between "2024-03-01" "2024-02-28")`:                                      "-2",
		`(time.days-between "2025-03-09T00:00:00-05:00" "2025-03-10T00:00:00-04:00")`:        "1",
		`(time.sub "2025-03-10T00:00:00-04:00" "2025-03-09T00:00:00-05:00")`:                 "82800000000000",
		`(time.days-between "2025-03-09T04:30:00Z" "2025-03-09T05:30:00Z" "NY")`:             "1",
		`(time.format "2025-03-09T07:00:00Z" "15:04" "NY")`:                                  "03:00",
		`(time.format "2024-02-29" "Monday")`:                                                "Thursday",
		`(time.format "14:30" "3:04 PM")`:                                                    "2:30 PM",
		`(time.sub "00:00" "23:59")`:                                                         "-86340000000000",
		`(time.sub "00:00:01" "00:00:00.25")`:                                                "750000000",
	} {
		check(t, s, src, want)
	}
	for _, src := range []string{
		`(time.add (time.from-unix 0) 1.5)`,
		`(time.hours "1h")`,
		`(time.format-duration 9223372036854775808)`,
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

func TestNativeTimeValues(t *testing.T) {
	rt := New(Config{})
	epoch := time.Unix(0, 0).UTC()
	if err := rt.Register("clock.echo t d", "Echo time values.", func(_ context.Context, args []any) (any, error) {
		if len(args) != 2 || args[0] != epoch || args[1] != int64(time.Minute) {
			t.Errorf("unexpected arguments %#v", args)
		}
		return []any{epoch, time.Minute}, nil
	}); err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	r, err := s.Eval(ctx, `(define t (time.from-unix 0)) (define d (time.duration "1m")) (clock.echo t d)`)
	if err != nil {
		t.Fatal(err)
	}
	got := r.Value.([]any)
	if got[0] != epoch || got[1] != int64(time.Minute) {
		t.Fatalf("lost Go types %#v", got)
	}
	for src, want := range map[string]string{
		`[(type t) (type d) (type (time.add t d)) (type (time.sub t t))]`: `["time","integer","time","integer"]`,
		`(json.stringify [t d])`:                                                             `["1970-01-01T00:00:00Z",60000000000]`,
		`(map (json.parse (json.stringify [t d])) type)`:                                     `["string","integer"]`,
		`(= t (time.parse "1970-01-01T01:00:00+01:00"))`:                                     "true",
		`(= [t d] [(time.parse (str t)) (time.duration (time.format-duration d))])`:          "true",
		`[(= t (str t)) (= d 60000000000) (< t (time.add t d)) (> d (time.duration "59s"))]`: "[false,true,true,true]",
		`(sort [d (time.duration "-1s")])`:                                                   `[-1000000000,60000000000]`,
		`(time.format-duration (+ (time.duration "1h") (time.duration "30m")))`:              "1h30m0s",
		`(-> (time.add t (+ d 1)) (time.sub (time.add t d)) (json.stringify) (json.parse))`:  "1",
		`[(time.milliseconds 1500000) (time.microseconds -1500)]`:                            "[1.5,-1.5]",
		`[(time.minutes d) (time.seconds d)]`:                                                "[1,60]",
	} {
		check(t, s, src, want)
	}
}

func TestTimeComposition(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`(time.add-date "2026-12-29" 0 0 (math.ceil (/ 391 14)))`: "2027-01-26",
		`(time.add-date "2026-01-01" 0 0 (/ 120 2))`:              "2026-03-02",
		`(time.format-duration (/ (time.duration "1h52m") 1.4))`:  "1h20m0s",
		`(time.format-duration -1.5)`:                             "-2ns",
		`(time.weekday "2024-02-29")`:                             "Thursday",
		`(time.weekday "2024-03-01T01:00:00+02:00" "UTC")`:        "Thursday",
		`(time.add "19:25" (time.duration "2h47m"))`:              "22:12",
		`(time.add "00:00" 1.0)`:                                  "00:00:00.000000001",
		`(time.add "00:01" (time.duration "-1m"))`:                "00:00",
		`(time.sub (time.add "12:00" -1) "12:00")`:                "-1",
	} {
		check(t, s, src, want)
	}
	for src, hint := range map[string]string{
		`(time.add "23:59" (time.duration "1m"))`:  "timestamp",
		`(time.add "00:00" -1)`:                    "timestamp",
		`(time.add "12:00" (time.duration "24h"))`: "timestamp",
		`(time.add-date "2026-01-01" 0 0 1.5)`:     "integer",
		`(time.add "12:00" 1.5)`:                   "integer",
		`(time.weekday "12:00")`:                   "date",
		`(time.format-duration 1e20)`:              "int64",
	} {
		if _, err := s.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), hint) {
			t.Errorf("%s: expected %q, got %v", src, hint, err)
		}
	}
}
