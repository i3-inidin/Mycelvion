// The times of day and the days of a cron expression.

package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrInvalid is wrapped when a schedule cannot be used. Its text says why, for the person who wrote it.
var ErrInvalid = errors.New("no usable schedule")

// dayMinutes is the number of minutes of a day.
const dayMinutes = 24 * 60

// values are the numbers that a field of an expression names, one bit for each.
type values uint64

// has reports whether a number is one of them.
func (v values) has(number int) bool {
	return v>>number&1 == 1
}

// Cron is an expression with the five fields of POSIX: minute, hour, day of the month, month, and day of
// the week, where 0 is Sunday. Every field is a list of numbers and ranges, or a star; ranges and stars
// can have a step.
type Cron struct {
	minutes, hours, days, months, weekdays values
	// everyDay and everyWeekday say that the field begins with a star. If neither does, a day has to be
	// one of the month or one of the week, not both.
	everyDay, everyWeekday bool
}

// fields are the names and limits of the five fields.
var fields = []struct {
	name            string
	lowest, highest int
}{{"minute", 0, 59}, {"hour", 0, 23}, {"day of the month", 1, 31}, {"month", 1, 12}, {"day of the week", 0, 6}}

// partPattern is one part of a list: a star, a number or a range, and a step.
var partPattern = regexp.MustCompile(`^(?:\*|([0-9]{1,2})(-[0-9]{1,2})?)(/[0-9]{1,2})?$`)

// ParseCron reads an expression.
func ParseCron(text string) (Cron, error) {
	parts := strings.Fields(text)
	if len(parts) != len(fields) {
		return Cron{}, fmt.Errorf("%w: a cron expression has five fields", ErrInvalid)
	}
	read := make([]values, len(fields))
	for index, field := range fields {
		numbers, err := parseField(parts[index], field.lowest, field.highest)
		if err != nil {
			return Cron{}, fmt.Errorf("%w: %s %.40q: %w", ErrInvalid, field.name, parts[index], err)
		}
		read[index] = numbers
	}
	return Cron{
		minutes: read[0], hours: read[1], days: read[2], months: read[3], weekdays: read[4],
		everyDay: strings.HasPrefix(parts[2], "*"), everyWeekday: strings.HasPrefix(parts[4], "*"),
	}, nil
}

// parseField reads a list.
func parseField(text string, lowest, highest int) (values, error) {
	var all values
	for part := range strings.SplitSeq(text, ",") {
		matched := partPattern.FindStringSubmatch(part)
		if matched == nil {
			return 0, errors.New("only numbers, ranges, stars and steps")
		}
		from, to, step := lowest, highest, 1
		if matched[1] != "" {
			from = number(matched[1])
			to = from
			if matched[2] != "" {
				to = number(matched[2][1:])
			} else if matched[3] != "" {
				return 0, errors.New("a step needs a range or a star")
			}
		}
		if matched[3] != "" {
			step = number(matched[3][1:])
		}
		if from < lowest || to > highest || from > to || step == 0 {
			return 0, fmt.Errorf("only %d to %d, the smaller number first", lowest, highest)
		}
		for each := from; each <= to; each += step {
			all |= 1 << each
		}
	}
	return all, nil
}

// number reads one or two digits.
func number(digits string) int {
	read, _ := strconv.Atoi(digits) // the pattern has made sure of it
	return read
}

// isOn reports whether the expression has times on a day.
func (c Cron) isOn(day time.Time) bool {
	ofMonth, ofWeek := c.days.has(day.Day()), c.weekdays.has(int(day.Weekday()))
	if !c.everyDay && !c.everyWeekday {
		return c.months.has(int(day.Month())) && (ofMonth || ofWeek)
	}
	return c.months.has(int(day.Month())) && ofMonth && ofWeek
}

// times returns the times of a day that has any, in minutes since midnight.
func (c Cron) times() []int {
	var all []int
	for minute := range dayMinutes {
		if c.hours.has(minute/60) && c.minutes.has(minute%60) {
			all = append(all, minute)
		}
	}
	return all
}

// pause returns the shortest time between two times, also from one day to the next.
func (c Cron) pause() time.Duration {
	all := c.times()
	shortest := all[0] + dayMinutes - all[len(all)-1]
	for index := range all[1:] {
		shortest = min(shortest, all[index+1]-all[index])
	}
	return time.Duration(shortest) * time.Minute
}
