package mz

import (
	"context"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestScaledDuration(t *testing.T) {
	rt := New(Config{})
	result, err := rt.Eval(t.Context(), `(time.hours (/ (time.duration "5h1m2s") 1.75))`)
	want := float64(18062*time.Second) / 1.75 / float64(time.Hour)
	if err != nil || result.Value != want {
		t.Fatal(result, err)
	}
	for _, unit := range []string{"hours", "minutes", "seconds", "milliseconds", "microseconds"} {
		src := "(time." + unit + " -0.5)"
		result, err := rt.Eval(t.Context(), src)
		if err != nil || result.Value.(float64) >= 0 {
			t.Errorf("%s: %v %v", src, result, err)
		}
	}
}

func TestCalendarAndClock(t *testing.T) {
	s := New(Config{}).NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`(-> "Mar 8 2025 12:00" (time.parse "Jan 2 2006 15:04" "America/New_York") (time.add-date 0 0 1))`: "2025-03-09T12:00:00-04:00",
		`(time.add "2025-03-08T12:00:00-05:00" (time.duration "24h") "America/New_York")`:                  "2025-03-09T13:00:00-04:00",
		`(time.add-date "2024-01-31" 0 1 0)`:                                                               "2024-03-02",
		`(time.add-date "2024-02-29" 1 0 0)`:                                                               "2025-03-01",
		`(time.add "1970-01-01T00:00:00Z" (time.duration "-1ns"))`:                                         "1969-12-31T23:59:59.999999999Z",
		`(time.sub "2025-01-01T01:00:00+01:00" "2025-01-01T00:00:00Z")`:                                    "0",
		`(time.hours (time.sub "12:30" "09:00"))`:                                                          "3.5",
		`(time.unix "1969-12-31T23:59:59.9Z")`:                                                             "-1",
		`(-> 1700000000 (time.from-unix) (time.unix))`:                                                     "1700000000",
		`(time.duration "-1h30m")`:                                                                         "-5400000000000",
		`(time.add-date "2024-02-28" 0 0 1)`:                                                               "2024-02-29",
		`(time.add-date "2024-03-01" 0 0 -1)`:                                                              "2024-02-29",
		`(time.days-between "2024-03-01" "2024-02-28")`:                                                    "-2",
		`(time.days-between "2025-03-09T00:00:00-05:00" "2025-03-10T00:00:00-04:00")`:                      "1",
		`(time.sub "2025-03-10T00:00:00-04:00" "2025-03-09T00:00:00-05:00")`:                               "82800000000000",
		`(time.days-between "2025-03-09T04:30:00Z" "2025-03-09T05:30:00Z" "America/New_York")`:             "1",
		`(time.format "2025-03-09T07:00:00Z" "15:04" "America/New_York")`:                                  "03:00",
		`(time.format "2024-02-29" "Monday")`:                                                              "Thursday",
		`(time.format "14:30" "3:04 PM")`:                                                                  "2:30 PM",
		`(time.sub "00:00" "23:59")`:                                                                       "-86340000000000",
		`(time.sub "00:00:01" "00:00:00.25")`:                                                              "750000000",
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
		`(time.add-date "2023-02-29" 0 0 1)`,
		`(time.add-date "9999-12-31" 0 0 1)`,
		`(time.days-between "2024-02-29" "2024-03-01" "Local")`,
		`(time.format "2026-01-01T00:00:00Z" "15:04" "")`,
		`(time.format "2026-01-01T00:00:00Z" "15:04" "../UTC")`,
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

func TestDefaultTimeLocation(t *testing.T) {
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	rt := New(Config{DefaultTimeLocation: pacific})
	if err := rt.Register("clock.epoch", "Unix epoch.", func(context.Context, []any) (any, error) { return time.Unix(0, 0).UTC(), nil }); err != nil {
		t.Fatal(err)
	}
	s := rt.NewSession()
	defer s.Close()
	for src, want := range map[string]string{
		`(time.parse "09:30" "15:04")`:                                       "0000-01-01T09:30:00Z",
		`(time.parse "2027-05-12T09:00:00.123")`:                             "2027-05-12T09:00:00.123-07:00",
		`(time.parse "2027-05-12T09:00:00-08:00")`:                           "2027-05-12T10:00:00-07:00",
		`(time.parse "2027-05-12T16:00:00Z")`:                                "2027-05-12T09:00:00-07:00",
		`(time.parse "2027-12-12T16:00:00Z")`:                                "2027-12-12T08:00:00-08:00",
		`(time.parse "2027-05-12 09:00" "2006-01-02 15:04")`:                 "2027-05-12T09:00:00-07:00",
		`(time.parse "2027-05-12 09:00" "2006-01-02 15:04" "UTC")`:           "2027-05-12T09:00:00Z",
		`(time.add-date "2027-03-13T09:00:00" 0 0 1)`:                        "2027-03-14T09:00:00-07:00",
		`(time.add "2027-03-13T09:00:00-08:00" (time.duration "24h"))`:       "2027-03-14T10:00:00-07:00",
		`(time.add "2027-11-06T09:00:00" (time.duration "24h"))`:             "2027-11-07T08:00:00-08:00",
		`(time.sub "2027-11-07T01:30:00-08:00" "2027-11-07T01:30:00-07:00")`: "3600000000000",
		`(json.stringify (time.from-unix 0))`:                                `"1969-12-31T16:00:00-08:00"`,
		`(clock.epoch)`:                                                      "1969-12-31T16:00:00-08:00",
		`(time.format (clock.epoch) "15:04" "UTC")`:                          "00:00",
		`(time.weekday "1970-01-01")`:                                        "Thursday",
		`(time.weekday "1970-01-01T00:00:00Z")`:                              "Wednesday",
		`(time.format "19:25" "15:04")`:                                      "19:25",
	} {
		check(t, s, src, want)
	}
	for src, hint := range map[string]string{
		`(time.parse "2027-03-14T02:30:00")`:                 "nonexistent",
		`(time.parse "2027-11-07T01:30:00")`:                 "ambiguous",
		`(time.parse "2027-11-07 01:30" "2006-01-02 15:04")`: "ambiguous",
	} {
		if _, err := s.Eval(ctx, src); err == nil || !strings.Contains(err.Error(), hint) || !strings.Contains(err.Error(), "offset") {
			t.Errorf("%s: %v", src, err)
		}
	}
	if _, err := New(Config{}).Eval(ctx, `(time.parse "2027-05-12T09:00:00")`); err == nil || !strings.Contains(err.Error(), "missing UTC offset") {
		t.Errorf("missing offset: %v", err)
	}
}

func TestExplicitZone(t *testing.T) {
	s := New(Config{DefaultTimeLocation: time.UTC}).NewSession()
	defer s.Close()
	check(t, s, `(time.format "2026-05-12T09:00:00" "15:04 -07:00" "America/Los_Angeles")`, "09:00 -07:00")
	check(t, s, `(time.parse "2026-02-21 10:00 PST" "2006-01-02 15:04 MST" "America/Los_Angeles")`, "2026-02-21T10:00:00-08:00")
	for _, src := range []string{
		`(time.parse "2026-02-21 10:00 PST" "2006-01-02 15:04 MST")`,
		`(time.parse "2026-07-21 10:00 PST" "2006-01-02 15:04 MST" "America/Los_Angeles")`,
		`(time.format "2026-03-08T02:30:00" "15:04" "America/Los_Angeles")`,
	} {
		if _, err := New(Config{}).Eval(ctx, src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}
