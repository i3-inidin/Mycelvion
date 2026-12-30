// What the events of other components say about consequences that K21 has asked for.

package intake

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// outcome has what K21 reads from these events.
type outcome struct {
	Halt     wire.ID `json:"halt"`
	Returned bool    `json:"returned"`

	Kind     string  `json:"kind"`
	Entry    wire.ID `json:"entry"`
	State    string  `json:"state"`
	Incident wire.ID `json:"incident"`
}

// outcomes says for the types of events what K21 notes.
var outcomes = map[string]func(ctx context.Context, taker Taker, said outcome) error{
	// A new halt is no news: K14 has answered the order. One that comes back after its release is.
	"k14.halted": func(ctx context.Context, taker Taker, said outcome) error {
		if !said.Returned {
			return nil
		}
		return taker.Halted(ctx, said.Halt, true)
	},
	"k04.admission.changed": admission,
	"k14.released": func(ctx context.Context, taker Taker, said outcome) error {
		return taker.Halted(ctx, said.Halt, false)
	},
}

// admission gives a taker what K04 tells about the admission of an agent. One that is only proposed,
// rejected or suspended says nothing about a revalidation.
func admission(ctx context.Context, taker Taker, said outcome) error {
	over := slices.Contains([]string{"admitted", "expired", "revoked", "superseded"}, said.State)
	blocked := said.State == "revalidation"
	if said.Kind != "agent" || !over && !blocked {
		return nil
	}
	return taker.Admitted(ctx, desk.Admission{
		Entry: said.Entry, Blocked: blocked, Incident: said.Incident, Over: over,
	})
}

// note gives a taker what an event says about a consequence, and reports whether it is such an event.
func note(ctx context.Context, taker Taker, event events.Event) (bool, error) {
	take, known := outcomes[event.Type]
	if !known {
		return false, nil
	}
	var said outcome
	if err := event.Decode(&said); err != nil {
		return true, err
	}
	return true, take(ctx, taker, said)
}
