// What is wrong with a unit, in words for people.

package units

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// fault says what a failure at an address tells about the unit. It returns nothing if the check only could not
// see how the unit is, or if there is no failure.
func fault(ctx context.Context, failure error) string {
	var waiting *notReady
	switch {
	case failure == nil:
		return ""
	case errors.Is(failure, identity.ErrNoFreshList):
		return "K22 gives no current revocation list, so nobody can rely on its certificate."
	case errors.Is(failure, identity.ErrWrongPeer):
		return "Another component of the installation answers at its address."
	case errors.Is(failure, identity.ErrRevoked):
		return "Its certificate is revoked."
	case errors.Is(failure, identity.ErrUntrusted):
		return "What answers at its address has no valid certificate of the installation."
	case errors.As(failure, &waiting):
		return waiting.sentence()
	case ctx.Err() != nil, answered(failure):
		return ""
	default:
		return "It did not answer, or it did not prove its name."
	}
}

// answered reports whether the unit has answered, though not with what it was asked for. It has proved its name
// before that.
func answered(failure error) bool {
	received, isProblem := problem.As(failure)
	return isProblem && (received.Origin != nil || received.HasReason("internal.bad_response"))
}

// notReady is what a unit says that cannot do its work now.
type notReady struct{ unit.State }

// Error says since when that is so, and for whom the unit waits.
func (n *notReady) Error() string {
	text := "not ready since " + n.Since.String()
	for _, missing := range n.WaitsFor {
		text += ", waits for " + missing.Component + " (" + missing.Code + ")"
	}
	return text
}

// sentence says it for people.
func (n *notReady) sentence() string {
	var names []string
	for _, missing := range n.WaitsFor {
		if !slices.Contains(names, missing.Component) {
			names = append(names, missing.Component)
		}
	}
	if len(names) == 0 {
		return "It is not ready, and it waits for no other component. Its log says why."
	}
	return "It is not ready, because it waits for " + strings.Join(names, ", ") + "."
}
