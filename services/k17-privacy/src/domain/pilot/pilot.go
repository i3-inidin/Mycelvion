// Package pilot has the rules of the pilot mode of an area (K17 LLD 5). It tells people that the platform is
// on trial. It limits nobody: a rule in the policy set of the area does.
package pilot

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrUnfit is returned for a setting that cannot be kept; its text says why.
var ErrUnfit = errors.New("the setting does not fit")

// State is where a pilot stands.
type State string

// The states of a pilot. Over means that its end has passed and nobody has ended it yet.
const (
	Off     State = "off"
	Planned State = "planned"
	Running State = "running"
	Over    State = "over"
)

// Change is what somebody has done with a pilot.
type Change string

// The changes of a pilot; Same is none.
const (
	Same     Change = ""
	Enabled  Change = "enabled"
	Changed  Change = "changed"
	Disabled Change = "disabled"
)

// Setting is the pilot mode of an area. An area without one has the zero value.
type Setting struct {
	Enabled bool `json:"enabled"`
	// Groups are the groups of the IDM that take part, each once and in their order.
	Groups []string       `json:"groups,omitzero"`
	Start  wire.Timestamp `json:"start,omitzero"`
	End    wire.Timestamp `json:"end,omitzero"`
}

// Pilot is a setting with its state.
type Pilot struct {
	State State `json:"state"`
	Setting
}

// Check returns the setting as it is kept, or an error that says why it cannot be.
func (s Setting) Check() (Setting, error) {
	dated := !s.Start.IsZero() && !s.End.IsZero()
	switch {
	case !s.Enabled && (len(s.Groups) > 0 || !s.Start.IsZero() || !s.End.IsZero()):
		return Setting{}, fmt.Errorf("%w: a pilot that is off has no groups and no dates", ErrUnfit)
	case s.Enabled && (len(s.Groups) == 0 || !dated):
		return Setting{}, fmt.Errorf("%w: a pilot needs groups, a start and an end", ErrUnfit)
	case s.Enabled && !s.End.After(s.Start.Time):
		return Setting{}, fmt.Errorf("%w: the end is not later than the start", ErrUnfit)
	}
	s.Groups = slices.Compact(slices.Sorted(slices.Values(s.Groups)))
	return s, nil
}

// At returns the pilot as it stands at a time.
func (s Setting) At(now time.Time) Pilot {
	state := Over
	switch {
	case !s.Enabled:
		state = Off
	case now.Before(s.Start.Time):
		state = Planned
	case now.Before(s.End.Time):
		state = Running
	}
	return Pilot{state, s}
}

// From returns what somebody has done who has put this setting in the place of another one.
func (s Setting) From(before Setting) Change {
	same := s.Enabled == before.Enabled && slices.Equal(s.Groups, before.Groups) &&
		s.Start.Equal(before.Start.Time) && s.End.Equal(before.End.Time)
	switch {
	case same:
		return Same
	case !before.Enabled:
		return Enabled
	case !s.Enabled:
		return Disabled
	default:
		return Changed
	}
}
