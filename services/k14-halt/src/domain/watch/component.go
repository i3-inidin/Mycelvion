// The parts of the trust kernel that K14 watches, and what it does when one is missing. These are all
// of its reactions (K14 LLD 3.5).

package watch

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// ErrHalted is the answer of a component that says itself that it does not work.
var ErrHalted = errors.New("it says that it is halted")

// Ask asks a component whether it works. The error is ErrHalted if it answers that it does not.
type Ask func(ctx context.Context) error

// Component is a part of the trust kernel without which the installation cannot go on as before.
type Component struct {
	// name is the one in its certificate.
	name string
	// reason and effect are those of the halt.
	reason halts.Code
	effect halts.Effect
	// silence is how long K14 waits for a sign of life.
	silence time.Duration
	// beats says that the component sends heartbeats. K14 asks it only when they stay away, and
	// believes it at once when it says that it is halted.
	beats bool
	ask   Ask
}

// Evidence is K13. Without it nothing can be proved, so everything stops.
func Evidence(silence time.Duration, ask Ask) Component {
	return Component{
		name: "k13", reason: halts.EvidenceMissing, effect: halts.Stop, silence: silence, beats: true, ask: ask,
	}
}

// Keys is K18. Without it nothing can be signed, so nothing acts; what needs no new key can go on.
func Keys(silence time.Duration, ask Ask) Component {
	return Component{
		name: "k18", reason: halts.KeysUnavailable, effect: halts.ReadOnly, silence: silence, ask: ask,
	}
}
