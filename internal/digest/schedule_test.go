package digest

import (
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := LoadTimezone(name)
	if err != nil {
		t.Fatal(err)
	}

	return loc
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}

	return t
}

func day(s string) Day {
	d, err := ParseDay(s)
	if err != nil {
		panic(err)
	}

	return d
}

// At on ordinary days and both daylight saving switch days, for zones that
// switch at different moments, a zone with a 30-minute offset and wall
// times that fall into the gap or happen twice.
func TestTheDigestTimeOfADay(t *testing.T) {
	cases := []struct {
		zone   string
		day    string
		clock  string
		want   string
		reason string
	}{
		{"Europe/Berlin", "2027-03-27", "07:00", "2027-03-27T06:00:00Z", "winter time, UTC+1"},
		{"Europe/Berlin", "2027-03-28", "07:00", "2027-03-28T05:00:00Z", "spring forward day: summer time from 02:00"},
		{"Europe/Berlin", "2027-03-28", "02:30", "2027-03-28T01:00:00Z", "02:30 doesn't exist: the first minute after the gap, 03:00"},
		{"Europe/Berlin", "2027-03-28", "02:00", "2027-03-28T01:00:00Z", "02:00 doesn't exist either"},
		{"Europe/Berlin", "2027-03-28", "03:00", "2027-03-28T01:00:00Z", "03:00 is the first minute after the gap"},
		{"Europe/Berlin", "2027-10-30", "07:00", "2027-10-30T05:00:00Z", "summer time, UTC+2"},
		{"Europe/Berlin", "2027-10-31", "07:00", "2027-10-31T06:00:00Z", "fall back day: winter time from 03:00"},
		{"Europe/Berlin", "2027-10-31", "02:30", "2027-10-31T00:30:00Z", "02:30 happens twice: the first one"},
		{"America/New_York", "2027-03-13", "07:00", "2027-03-13T12:00:00Z", "EST, UTC-5"},
		{"America/New_York", "2027-03-14", "07:00", "2027-03-14T11:00:00Z", "spring forward day: EDT"},
		{"America/New_York", "2027-03-14", "02:30", "2027-03-14T07:00:00Z", "the gap: 03:00 EDT"},
		{"America/New_York", "2027-11-07", "07:00", "2027-11-07T12:00:00Z", "fall back day: EST again"},
		{"America/New_York", "2027-11-07", "01:30", "2027-11-07T05:30:00Z", "01:30 happens twice: the EDT one"},
		{"Asia/Kolkata", "2027-03-28", "07:00", "2027-03-28T01:30:00Z", "UTC+5:30, no daylight saving"},
		{"Asia/Kolkata", "2027-10-31", "05:30", "2027-10-31T00:00:00Z", "UTC+5:30"},
		{"Australia/Lord_Howe", "2027-10-03", "02:15", "2027-10-02T15:30:00Z", "a 30-minute switch: 02:00 to 02:30"},
		{"UTC", "2027-06-01", "11:00", "2027-06-01T11:00:00Z", "UTC"},
		{"UTC", "2027-06-01", "23:30", "2027-06-01T23:30:00Z", "late in the evening"},
		{"America/Nuuk", "2027-03-27", "23:30", "2027-03-28T00:59:00Z", "the gap runs 23:00 to midnight: the last minute before it, 22:59"},
	}
	for _, c := range cases {
		minute, ok := ParseClock(c.clock)
		if !ok {
			t.Fatalf("clock %q", c.clock)
		}
		s := Schedule{Minute: minute, Location: zone(t, c.zone)}
		if got := s.At(day(c.day)); !got.Equal(utc(c.want)) {
			t.Errorf("%s %s %s (%s): %s, want %s", c.zone, c.day, c.clock, c.reason, got.UTC().Format(time.RFC3339), c.want)
		}
	}
}

// Next across the switch days: each morning goes out once, at the local
// time, the day after the last one.
func TestTheNextDigestAcrossTheSwitchDays(t *testing.T) {
	cases := []struct {
		zone     string
		weekdays bool
		now      string
		last     string
		want     []string // the next digests in turn, each found from the one before
	}{
		{"Europe/Berlin", false, "2027-03-26T12:00:00Z", "2027-03-26", []string{
			"2027-03-27T06:00:00Z", "2027-03-28T05:00:00Z", "2027-03-29T05:00:00Z",
		}},
		{"Europe/Berlin", false, "2027-10-29T12:00:00Z", "2027-10-29", []string{
			"2027-10-30T05:00:00Z", "2027-10-31T06:00:00Z", "2027-11-01T06:00:00Z",
		}},
		{"America/New_York", false, "2027-03-12T18:00:00Z", "2027-03-12", []string{
			"2027-03-13T12:00:00Z", "2027-03-14T11:00:00Z", "2027-03-15T11:00:00Z",
		}},
		{"America/New_York", false, "2027-11-05T18:00:00Z", "2027-11-05", []string{
			"2027-11-06T11:00:00Z", "2027-11-07T12:00:00Z", "2027-11-08T12:00:00Z",
		}},
		{"Asia/Kolkata", false, "2027-03-27T00:00:00Z", "", []string{
			"2027-03-27T01:30:00Z", "2027-03-28T01:30:00Z", "2027-03-29T01:30:00Z",
		}},
		// Weekdays only: Friday 11 June 2027, then Monday.
		{"Europe/Berlin", true, "2027-06-10T12:00:00Z", "2027-06-10", []string{
			"2027-06-11T05:00:00Z", "2027-06-14T05:00:00Z", "2027-06-15T05:00:00Z",
		}},
	}
	for _, c := range cases {
		s := Schedule{Minute: DefaultMinute, WeekdaysOnly: c.weekdays, Location: zone(t, c.zone)}
		now := utc(c.now)
		var last Day
		if c.last != "" {
			last = day(c.last)
		}
		for _, want := range c.want {
			d, at := s.Next(now, last)
			if !at.Equal(utc(want)) || d != DayOf(at, s.Location) {
				t.Errorf("%s from %s (last %s): %s on %s, want %s", c.zone, now.Format(time.RFC3339), last, at.UTC().Format(time.RFC3339), d, want)
				break
			}
			// The scheduler runs a few seconds after the time and claims it.
			now, last = at.Add(20*time.Second), d
		}
	}
}

func TestNextLeavesOutTodayOnceItsTimeHasPassedOrItWasSent(t *testing.T) {
	berlin := zone(t, "Europe/Berlin")
	s := Schedule{Minute: 7 * 60, Location: berlin}

	// Turned on at 06:30: this morning still.
	if d, at := s.Next(utc("2027-06-01T04:30:00Z"), Day{}); d != day("2027-06-01") || !at.Equal(utc("2027-06-01T05:00:00Z")) {
		t.Errorf("before the time: %s %s", d, at)
	}
	// Turned on at 07:30: tomorrow.
	if d, _ := s.Next(utc("2027-06-01T05:30:00Z"), Day{}); d != day("2027-06-02") {
		t.Errorf("after the time: %s", d)
	}
	// Today's went out at 07:00, then the time moved to 08:00: tomorrow.
	s.Minute = 8 * 60
	if d, _ := s.Next(utc("2027-06-01T05:10:00Z"), day("2027-06-01")); d != day("2027-06-02") {
		t.Errorf("after today's digest: %s", d)
	}
	// Weekdays only, turned on on Saturday: Monday.
	s.WeekdaysOnly = true
	if d, _ := s.Next(utc("2027-06-05T10:00:00Z"), Day{}); d != day("2027-06-07") || d.Weekday() != time.Monday {
		t.Errorf("weekdays only from a Saturday: %s", d)
	}
}

func TestADigestIsLateAfterThreeHours(t *testing.T) {
	due := utc("2027-06-01T05:00:00Z")
	for _, c := range []struct {
		after time.Duration
		late  bool
	}{{0, false}, {time.Minute, false}, {3 * time.Hour, false}, {3*time.Hour + time.Second, true}, {7 * time.Hour, true}} {
		if Late(due, due.Add(c.after)) != c.late {
			t.Errorf("%s after: late %v", c.after, !c.late)
		}
	}
}

func TestTimezonesAreIANANamesOnly(t *testing.T) {
	for _, name := range []string{"Europe/Berlin", "America/Argentina/Buenos_Aires", "Asia/Kolkata", "UTC", "Etc/GMT+5", "America/Port-au-Prince"} {
		if _, err := LoadTimezone(name); err != nil {
			t.Errorf("%q refused: %v", name, err)
		}
	}
	for _, name := range []string{"", "Local", "Mars/Olympus", "../etc/passwd", "Europe/../Berlin", "/Europe/Berlin", "Europe/Berlin ", "europe berlin"} {
		if _, err := LoadTimezone(name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

func TestDigestTimesAreEveryHalfHourOfTheDay(t *testing.T) {
	all := Minutes()
	if len(all) != 48 || ClockOf(all[0]) != "00:00" || ClockOf(all[len(all)-1]) != "23:30" {
		t.Errorf("times %v", all)
	}
	for _, c := range []struct {
		clock string
		ok    bool
	}{{"07:00", true}, {"00:00", true}, {"23:30", true}, {"04:30", true}, {"18:00", true}, {"24:00", false}, {"07:15", false}, {"7:00", false}, {"07:00:00", false}} {
		minute, parsed := ParseClock(c.clock)
		if (parsed && ValidMinute(minute)) != c.ok {
			t.Errorf("%q: valid %v", c.clock, !c.ok)
		}
	}
}

func TestWhenSaysTheDayInWords(t *testing.T) {
	berlin := zone(t, "Europe/Berlin")
	now := utc("2027-06-01T20:00:00Z") // Tuesday 22:00 in Berlin
	for _, c := range []struct{ at, want string }{
		{"2027-06-01T21:30:00Z", "today at 23:30"},
		{"2027-06-02T05:00:00Z", "tomorrow at 07:00"},
		{"2027-06-04T05:00:00Z", "Friday at 07:00"},
		{"2027-06-07T05:00:00Z", "Monday at 07:00"},
		{"2027-06-08T05:00:00Z", "8 June at 07:00"},
	} {
		if got := When(now, utc(c.at), berlin); got != c.want {
			t.Errorf("%s: %q, want %q", c.at, got, c.want)
		}
	}
}
