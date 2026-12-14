// Package digest holds The Digest's rules that need no framework:
// when a person's digest is due in their timezone (with daylight saving
// handled), when a run is too late, and the signed links in the email.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package digest

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	// The timezone database goes into every binary that schedules
	// digests, so a server or container without /usr/share/zoneinfo still
	// knows Europe/Berlin (about 450 KB).
	_ "time/tzdata"
)

// The times a digest can be set to: any time of the day, 00:00 to 23:30
// local time in steps of 30 minutes, 07:00 unless the person picks another.
const (
	EarliestMinute = 0
	LatestMinute   = 23*60 + 30
	MinuteStep     = 30
	DefaultMinute  = 7 * 60
)

// StoryCounts are the numbers of stories a digest can hold; DefaultStories
// is the one it starts with.
var StoryCounts = []int{5, 7, 10}

const DefaultStories = 7

// LateAfter is how long after its time a digest may still go out. Later
// than that (an outage, a backlog), it is skipped: nobody wants the 07:00
// email at noon.
const LateAfter = 3 * time.Hour

// A mail scanner (a corporate gateway, a security filter) follows every
// link of an email within seconds of its arrival; a reader opens one. When
// ScannerBurst or more links of one digest are opened within ScannerWindow,
// those opens are a scanner's and don't count.
const (
	ScannerBurst  = 3
	ScannerWindow = 2 * time.Second
)

// LinkLifetime is how long the story links in a digest record opens.
const LinkLifetime = 14 * 24 * time.Hour

// Day is a calendar day in the person's timezone.
type Day struct {
	Year  int
	Month time.Month
	Day   int
}

// DayOf is the day t falls on in loc.
func DayOf(t time.Time, loc *time.Location) Day {
	y, m, d := t.In(loc).Date()

	return Day{y, m, d}
}

// ParseDay reads a day written as 2006-01-02.
func ParseDay(s string) (Day, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Day{}, err
	}

	return DayOf(t, time.UTC), nil
}

func (d Day) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

func (d Day) IsZero() bool { return d == Day{} }

// AddDays returns the day n days later (earlier for a negative n).
func (d Day) AddDays(n int) Day {
	return DayOf(d.midnightUTC().AddDate(0, 0, n), time.UTC)
}

func (d Day) Weekday() time.Weekday { return d.midnightUTC().Weekday() }

// After reports whether d comes after e.
func (d Day) After(e Day) bool { return d.midnightUTC().After(e.midnightUTC()) }

func (d Day) midnightUTC() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// Schedule is when a person's digest goes out: at Minute after local
// midnight in Location, every day or on weekdays only.
type Schedule struct {
	Minute       int
	WeekdaysOnly bool
	Location     *time.Location
}

// Sends reports whether a digest goes out on day d.
func (s Schedule) Sends(d Day) bool {
	if !s.WeekdaysOnly {
		return true
	}
	w := d.Weekday()

	return w != time.Saturday && w != time.Sunday
}

// At is the moment of day d's digest: the local time Minute on d. On the
// day the clocks spring forward, a time that doesn't exist moves to the
// first minute after the gap, or to the last minute before it when the gap
// runs to midnight (Greenland's 23:00 to 24:00); on the day they fall
// back, a time that happens twice is its first occurrence, so the digest
// goes out once.
func (s Schedule) At(d Day) time.Time {
	wall := time.Date(d.Year, d.Month, d.Day, s.Minute/60, s.Minute%60, 0, 0, time.UTC)

	// Every offset the zone could have around that day; an instant whose
	// local wall clock reads wall exists for an offset only if converting
	// back gives wall again.
	var offsets []int
	for _, h := range []int{-48, -12, 0, 12, 48} {
		_, offset := wall.Add(time.Duration(h) * time.Hour).In(s.Location).Zone()
		if !slices.Contains(offsets, offset) {
			offsets = append(offsets, offset)
		}
	}
	var found []time.Time
	for _, offset := range offsets {
		t := wall.Add(-time.Duration(offset) * time.Second)
		if sameWall(t.In(s.Location), wall) {
			found = append(found, t)
		}
	}
	if len(found) > 0 {
		return slices.MinFunc(found, time.Time.Compare).In(s.Location)
	}

	// The wall time falls into a gap: read with the offset before the
	// change it lands after the change, in the zone period that starts
	// at the end of the gap, the first minute that exists.
	_, before := wall.Add(-48 * time.Hour).In(s.Location).Zone()
	start, _ := wall.Add(-time.Duration(before) * time.Second).In(s.Location).ZoneBounds()
	if DayOf(start, s.Location) != d {
		return start.Add(-time.Minute).In(s.Location)
	}

	return start.In(s.Location)
}

func sameWall(t, wall time.Time) bool {
	y, m, d := t.Date()
	wy, wm, wd := wall.Date()

	return y == wy && m == wm && d == wd && t.Hour() == wall.Hour() && t.Minute() == wall.Minute()
}

// Next is the first digest after now on a day after last (the day of the
// person's latest digest, sent or skipped; zero when there was none): its
// day and its moment.
func (s Schedule) Next(now time.Time, last Day) (Day, time.Time) {
	d := DayOf(now, s.Location).AddDays(-1)
	for range 16 {
		if (last.IsZero() || d.After(last)) && s.Sends(d) {
			if at := s.At(d); at.After(now) {
				return d, at
			}
		}
		d = d.AddDays(1)
	}

	// Unreachable for a valid schedule: a week always has a weekday.
	panic("digest: no next day within two weeks")
}

// Late reports whether a digest due at due is too late to go out at now.
func Late(due, now time.Time) bool {
	return now.Sub(due) > LateAfter
}

// ValidMinute reports whether minute is one of the times a digest can be
// set to.
func ValidMinute(minute int) bool {
	return minute >= EarliestMinute && minute <= LatestMinute && minute%MinuteStep == 0
}

// Minutes are the times a digest can be set to, in order.
func Minutes() []int {
	var all []int
	for m := EarliestMinute; m <= LatestMinute; m += MinuteStep {
		all = append(all, m)
	}

	return all
}

// Clocks are the times a digest can be set to, written as 07:00.
func Clocks() []string {
	var all []string
	for _, m := range Minutes() {
		all = append(all, ClockOf(m))
	}

	return all
}

// ClockOf writes minutes after midnight as 07:00.
func ClockOf(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// ParseClock reads a time written as 07:00 into minutes after midnight.
func ParseClock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}

	return t.Hour()*60 + t.Minute(), true
}

// ErrTimezone is a name that isn't an IANA timezone.
var ErrTimezone = errors.New("isn't a timezone")

var zoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-]*(/[A-Za-z0-9_+\-]+)*$`)

// LoadTimezone loads an IANA timezone by name, such as Europe/Berlin, from
// Go's timezone database. Names that only Go understands ("Local", the
// empty name) are refused, so the stored name means the same everywhere.
func LoadTimezone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > 64 || !zoneName.MatchString(name) {
		return nil, ErrTimezone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrTimezone
	}

	return loc, nil
}

// When says when a digest due at comes, seen from now in loc: "today at
// 07:00", "tomorrow at 07:00", "Monday at 07:00" within a week, else "14
// December at 07:00".
func When(now, at time.Time, loc *time.Location) string {
	today, day := DayOf(now, loc), DayOf(at, loc)
	clock := at.In(loc).Format("15:04")
	switch {
	case day == today:
		return "today at " + clock
	case day == today.AddDays(1):
		return "tomorrow at " + clock
	case !day.After(today.AddDays(6)):
		return day.Weekday().String() + " at " + clock
	default:
		return fmt.Sprintf("%d %s at %s", day.Day, day.Month, clock)
	}
}

var germanWeekdays = [...]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

// WhenDE is When in German: "morgen um 07:00", "Freitag um 07:00",
// "12.3. um 07:00".
func WhenDE(now, at time.Time, loc *time.Location) string {
	today, day := DayOf(now, loc), DayOf(at, loc)
	clock := at.In(loc).Format("15:04")
	switch {
	case day == today:
		return "heute um " + clock
	case day == today.AddDays(1):
		return "morgen um " + clock
	case !day.After(today.AddDays(6)):
		return germanWeekdays[day.Weekday()] + " um " + clock
	default:
		return fmt.Sprintf("%d.%d. um %s", day.Day, int(day.Month), clock)
	}
}
