// Duration of the contracts: ISO 8601 with weeks, days and smaller units.

package wire

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// Duration is a length of time as contracts carry it, e.g. PT15M or P7D. Years and months are
// refused, because their length is not fixed.
type Duration time.Duration

const day = 24 * time.Hour

// durationPattern bounds the digits of every part, so that no sum is too large for time.Duration.
var durationPattern = regexp.MustCompile(
	`^P(?:([0-9]{1,4})W|([0-9]{1,4})D)?(?:T(?:([0-9]{1,5})H)?(?:([0-9]{1,7})M)?(?:([0-9]{1,9})S)?)?$`)

// units belong to the groups of durationPattern.
var units = []time.Duration{7 * day, day, time.Hour, time.Minute, time.Second}

// ParseDuration reads a duration of a contract.
func ParseDuration(text string) (Duration, error) {
	parts := durationPattern.FindStringSubmatch(text)
	if parts == nil || text[len(text)-1] == 'P' || text[len(text)-1] == 'T' {
		return 0, fmt.Errorf("duration %.40q: %w", text, ErrMalformed)
	}
	var sum time.Duration
	for index, digits := range parts[1:] {
		if digits == "" {
			continue
		}
		count, err := strconv.Atoi(digits)
		if err != nil {
			return 0, fmt.Errorf("duration %.40q: %w", text, ErrMalformed)
		}
		sum += time.Duration(count) * units[index]
	}
	return Duration(sum), nil
}

// String returns the contract form in days, hours, minutes and seconds; anything smaller is cut off.
func (d Duration) String() string {
	left := time.Duration(d).Truncate(time.Second)
	if left <= 0 {
		return "PT0S"
	}
	text := "P"
	if days := left / day; days > 0 {
		text += strconv.Itoa(int(days)) + "D"
	}
	if left %= day; left > 0 {
		text += "T"
	}
	for index, letter := range []string{"H", "M", "S"} {
		unit := units[index+2]
		if count := left / unit; count > 0 {
			text += strconv.Itoa(int(count)) + letter
		}
		left %= unit
	}
	return text
}

// MarshalText implements encoding.TextMarshaler with the contract form.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := ParseDuration(string(text))
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
