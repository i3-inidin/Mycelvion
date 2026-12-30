// Limits as administrators define and change them (K16 LLD 4.1).

package limits

import (
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// What can be wrong with what an administrator wants.
var (
	// ErrUnknown says that the area has no such limit.
	ErrUnknown = errors.New("the area has no such limit")
	// ErrExists says that a limit with the name is there already.
	ErrExists = errors.New("the area has a limit with this name already")
	// ErrKey says that a limit would count recipients twice.
	ErrKey = errors.New("a recipient has its domain, so only one of the two can be in the key of a limit")
)

// Check returns an error when the key of the limit makes no sense.
func (l Limit) Check() error {
	if slices.Contains(l.Key, Recipient) && slices.Contains(l.Key, RecipientDomain) {
		return ErrKey
	}
	return nil
}

// Proof returns what the evidence chain says about a change of the limit (type k16.limit-definition).
func (l Limit) Proof(change string) map[string]any {
	return map[string]any{
		"limit": l.ID, "name": l.Name, "change": change, "unit": l.Unit, "period": l.Period, "maximum": l.Maximum,
	}
}

// Change is a new maximum for a limit of an area.
type Change struct {
	Area    wire.Area
	ID      wire.ID
	Maximum int64
}
