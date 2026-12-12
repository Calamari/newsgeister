package digest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bruteAt is the earliest moment of local day d whose wall clock reads the
// target minute or later, found minute by minute; the day's last minute
// when the day never reaches it (a gap up to midnight).
func bruteAt(d Day, minute int, loc *time.Location) time.Time {
	start := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC).Add(-15 * time.Hour)
	var last time.Time
	for t := start; t.Before(start.Add(52 * time.Hour)); t = t.Add(time.Minute) {
		l := t.In(loc)
		if DayOf(t, loc) != d {
			continue
		}
		last = t
		if l.Hour()*60+l.Minute() >= minute {
			return t
		}
	}

	return last
}

// systemZones are the IANA zones of the system's database that
// LoadTimezone takes.
func systemZones(t *testing.T) []string {
	t.Helper()
	root := "/usr/share/zoneinfo"
	if _, err := os.Stat(root); err != nil {
		t.Skip("no system timezone database at /usr/share/zoneinfo")
	}
	var out []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		name := strings.TrimPrefix(p, root+"/")
		if strings.HasPrefix(name, "posix") || strings.HasPrefix(name, "right") || strings.Contains(name, ".") {
			return nil
		}
		if _, err := LoadTimezone(name); err == nil {
			out = append(out, name)
		}
		return nil
	})

	return out
}

// At agrees with a minute-by-minute search in every zone, for every digest
// time, on every day of 2026 to 2028 where the zone's offset changes, and
// on the 15th of each month. About a minute, so only with
// DIGEST_EXHAUSTIVE=1:
//
//	DIGEST_EXHAUSTIVE=1 go test ./internal/digest -run Exhaustive
func TestExhaustiveAtMatchesAMinuteByMinuteSearch(t *testing.T) {
	if os.Getenv("DIGEST_EXHAUSTIVE") == "" {
		t.Skip("set DIGEST_EXHAUSTIVE=1 to check every zone (about a minute)")
	}
	zones := systemZones(t)
	if len(zones) < 300 {
		t.Fatalf("only %d zones found", len(zones))
	}
	bad := 0
	for _, z := range zones {
		loc, _ := LoadTimezone(z)
		for _, minute := range Minutes() {
			for d := (Day{2026, 1, 1}); !d.After(Day{2028, 12, 31}); d = d.AddDays(1) {
				mid := time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, time.UTC)
				_, before := mid.Add(-36 * time.Hour).In(loc).Zone()
				_, after := mid.Add(36 * time.Hour).In(loc).Zone()
				if before == after && d.Day != 15 {
					continue
				}
				got := Schedule{Minute: minute, Location: loc}.At(d)
				want := bruteAt(d, minute, loc)
				if !got.Equal(want) || DayOf(got, loc) != d {
					bad++
					if bad < 20 {
						t.Errorf("%s %s %s: At %s, the search %s", z, d, ClockOf(minute), got, want.In(loc))
					}
				}
			}
		}
	}
	t.Logf("%d zones checked", len(zones))
}

// Running the scheduler at each due moment gives one digest per local day,
// in order, without skipping a day it should send on, for three years in
// zones with odd offsets and daylight saving rules.
func TestNextGivesEverySendingDayOnceForThreeYears(t *testing.T) {
	for _, z := range []string{"Europe/Berlin", "America/New_York", "Asia/Kolkata", "Australia/Lord_Howe", "Asia/Kathmandu",
		"Pacific/Chatham", "America/St_Johns", "Africa/Casablanca", "Pacific/Apia", "Pacific/Kiritimati", "America/Santiago", "Asia/Gaza"} {
		loc, err := LoadTimezone(z)
		if err != nil {
			t.Fatal(err)
		}
		for _, weekdays := range []bool{false, true} {
			for _, minute := range Minutes() {
				s := Schedule{Minute: minute, WeekdaysOnly: weekdays, Location: loc}
				day, at := s.Next(time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC), Day{})
				for at.Before(time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC)) {
					next, nextAt := s.Next(at.Add(30*time.Second), day)
					if !next.After(day) {
						t.Fatalf("%s: the day after %s is %s", z, day, next)
					}
					for x := day.AddDays(1); next.After(x); x = x.AddDays(1) {
						if s.Sends(x) {
							t.Errorf("%s weekdays=%v %s: skipped %s (from %s to %s)", z, weekdays, ClockOf(minute), x, day, next)
						}
					}
					if !s.Sends(next) {
						t.Errorf("%s: %s is not a sending day", z, next)
					}
					day, at = next, nextAt
				}
			}
		}
	}
}
