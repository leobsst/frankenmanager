// Package cron runs the scheduled tasks of this machine: commands of the
// host, run by the daemon as its user at the times of a cron expression.
// They depend neither on Docker nor on the stack, and belong to no project
// (the workers package runs the commands of the PHP containers).
package cron

import (
	"strconv"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Schedule is a parsed cron expression: the minutes it matches, in the
// location of the times given.
type Schedule struct {
	minute, hour, dom, month, dow uint64 // a bit per value
	// Fields starting with *: the day is the one of the month AND of the
	// week when either is, else of the month OR of the week, as cron does
	anyDom, anyDow bool
	anyHour        bool
}

// macros are the expressions with a name.
var macros = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *", "@weekly": "0 0 * * 0",
	"@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

var (
	monthNames = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	dayNames   = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
)

// maxDays bounds the search of Next: a 29 February is 8 years away at most.
const maxDays = 9 * 366

// Parse parses a cron expression: five fields (minute, hour, day of the
// month, month, day of the week) of *, values, ranges, lists and steps,
// with the English names of the months and days, or a macro (@daily...).
func Parse(expr string) (Schedule, error) {
	expr = strings.ToLower(strings.TrimSpace(expr))
	fields := strings.Fields(expr)
	if m, ok := macros[expr]; ok {
		fields = strings.Fields(m)
	}
	if len(fields) != 5 {
		return Schedule{}, i18n.Errorf("Invalid schedule '%s': five fields (minute hour day month weekday), or one of %s.",
			expr, "@hourly, @daily, @weekly, @monthly, @yearly")
	}
	s := Schedule{anyHour: fields[1][0] == '*', anyDom: fields[2][0] == '*', anyDow: fields[4][0] == '*'}
	for i, f := range []struct {
		bits     *uint64
		min, max int
		names    []string // of the values from min
	}{
		{&s.minute, 0, 59, nil}, {&s.hour, 0, 23, nil}, {&s.dom, 1, 31, nil}, {&s.month, 1, 12, monthNames},
		{&s.dow, 0, 7, dayNames},
	} {
		bits, ok := parseField(fields[i], f.min, f.max, f.names)
		if !ok {
			return Schedule{}, i18n.Errorf("Invalid schedule '%s': '%s' is not valid there.", expr, fields[i])
		}
		*f.bits = bits
	}
	// Sunday is 0 or 7
	if s.dow&(1<<7) != 0 {
		s.dow |= 1
	}
	if s.Next(time.Now()).IsZero() {
		return Schedule{}, i18n.Errorf("The schedule '%s' never comes.", expr)
	}
	return s, nil
}

// parseField returns the values of a field as bits, false when invalid.
func parseField(field string, lo, hi int, names []string) (uint64, bool) {
	value := func(v string) (int, bool) {
		for i, n := range names {
			if v == n {
				return lo + i, true
			}
		}
		n, err := strconv.ParseUint(v, 10, 8)
		return int(n), err == nil && int(n) >= lo && int(n) <= hi
	}
	var bits uint64
	for _, part := range strings.Split(field, ",") {
		base, stepText, stepped := strings.Cut(part, "/")
		step := 1
		if stepped {
			n, err := strconv.ParseUint(stepText, 10, 8)
			if err != nil || n == 0 {
				return 0, false
			}
			step = int(n)
		}
		from, to := lo, hi
		if base != "*" {
			first, last, ranged := strings.Cut(base, "-")
			var ok bool
			if from, ok = value(first); !ok {
				return 0, false
			}
			switch {
			case ranged:
				if to, ok = value(last); !ok || to < from {
					return 0, false
				}
			case !stepped:
				to = from
			}
		}
		for v := from; v <= to; v += step {
			bits |= 1 << v
		}
	}
	return bits, true
}

func has(bits uint64, v int) bool { return bits&(1<<v) != 0 }

func (s Schedule) matchesDay(t time.Time) bool {
	if !has(s.month, int(t.Month())) {
		return false
	}
	dom, dow := has(s.dom, t.Day()), has(s.dow, int(t.Weekday()))
	if s.anyDom || s.anyDow {
		return dom && dow
	}
	return dom || dow
}

func (s Schedule) matchesTime(t time.Time) bool {
	if !has(s.minute, t.Minute()) || !has(s.hour, t.Hour()) {
		return false
	}
	// The hour that comes twice when the summer time ends counts once,
	// except for the tasks of every hour. The one skipped when it starts
	// does not come that day
	return s.anyHour || t.Add(-time.Hour).Hour() != t.Hour()
}

// Matches reports whether the minute of t is one of the schedule.
func (s Schedule) Matches(t time.Time) bool { return s.matchesDay(t) && s.matchesTime(t) }

// Next returns the first minute of the schedule after t, in its location,
// zero when there is none.
func (s Schedule) Next(t time.Time) time.Time {
	start := t.Truncate(time.Minute).Add(time.Minute)
	y, m, d := start.Date()
	for i := range maxDays {
		// Noon exists on every day, midnight not always (summer time)
		if day := time.Date(y, m, d+i, 12, 0, 0, 0, t.Location()); !s.matchesDay(day) {
			continue
		}
		at := time.Date(y, m, d+i, 0, 0, 0, 0, t.Location())
		if at.Before(start) {
			at = start
		}
		for end := time.Date(y, m, d+i+1, 0, 0, 0, 0, t.Location()); at.Before(end); at = at.Add(time.Minute) {
			if s.Matches(at) {
				return at
			}
		}
	}
	return time.Time{}
}
