// Timestamp of common.yaml: RFC 3339 in UTC with milliseconds.

package wire

import (
	"fmt"
	"strings"
	"time"
)

const timestampLayout = "2006-01-02T15:04:05.000Z"

// Timestamp is a point in time as contracts carry it: RFC 3339, UTC, milliseconds.
type Timestamp struct {
	time.Time
}

// Now returns the current time as a Timestamp.
func Now() Timestamp {
	return At(time.Now())
}

// At converts a time to a Timestamp; everything below a millisecond is cut off, so that a value
// survives encoding and decoding unchanged.
func At(t time.Time) Timestamp {
	return Timestamp{t.UTC().Truncate(time.Millisecond)}
}

// ParseTimestamp reads an RFC 3339 time in UTC. Other offsets are refused, because contracts name UTC.
func ParseTimestamp(text string) (Timestamp, error) {
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil || !strings.HasSuffix(text, "Z") {
		return Timestamp{}, fmt.Errorf("time stamp %.40q is not RFC 3339 in UTC: %w", text, ErrMalformed)
	}
	return At(parsed), nil
}

// String returns the contract form.
func (t Timestamp) String() string {
	return t.UTC().Format(timestampLayout)
}

// MarshalText implements encoding.TextMarshaler with the contract form.
func (t Timestamp) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

// MarshalJSON writes the contract form; without it the embedded time.Time would encode itself.
func (t Timestamp) MarshalJSON() ([]byte, error) {
	return []byte(`"` + t.String() + `"`), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (t *Timestamp) UnmarshalText(text []byte) error {
	parsed, err := ParseTimestamp(string(text))
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// UnmarshalJSON reads the contract form; without it the embedded time.Time would decode itself.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	text, found := strings.CutPrefix(string(data), `"`)
	text, closed := strings.CutSuffix(text, `"`)
	if !found || !closed {
		return fmt.Errorf("time stamp is not a string: %w", ErrMalformed)
	}
	return t.UnmarshalText([]byte(text))
}
