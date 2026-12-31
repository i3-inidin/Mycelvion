// What the events of other components say about consequences that K21 has asked for, and about what people
// had to do.

package intake

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
)

// outcome has what K21 reads from these events.
type outcome struct {
	Halt     wire.ID `json:"halt"`
	Returned bool    `json:"returned"`

	Kind       string  `json:"kind"`
	Admission  wire.ID `json:"admission"`
	Entry      wire.ID `json:"entry"`
	State      string  `json:"state"`
	ValidUntil string  `json:"valid_until"`
	Incident   wire.ID `json:"incident"`

	Execution  string         `json:"execution"`
	ResolvedAs string         `json:"resolved_as"`
	Finding    string         `json:"finding"`
	Agent      wire.Pseudonym `json:"agent"`

	Hold wire.ID        `json:"hold"`
	Area wire.Area      `json:"area"`
	Due  wire.Timestamp `json:"due"`
	at   time.Time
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
	"k02.finding": func(ctx context.Context, taker Taker, said outcome) error {
		if said.Finding != "agent_reassigned" {
			return nil
		}
		return taker.Reassigned(ctx, said.Agent)
	},
	"k04.admission.changed": admission,
	"k08.revalidation.passed": func(ctx context.Context, taker Taker, said outcome) error {
		return taker.Passed(ctx, said.Incident, said.Entry, said.at)
	},
	"k11.execution.unresolved": func(ctx context.Context, taker Taker, said outcome) error {
		if said.ResolvedAs == "" || said.ResolvedAs == "pending" {
			return nil
		}
		return taker.Met(ctx, obligations.ResolveExecution, said.Execution)
	},
	"k14.released": func(ctx context.Context, taker Taker, said outcome) error {
		return taker.Halted(ctx, said.Halt, false)
	},
	"k17.legal-hold.review-due": func(ctx context.Context, taker Taker, said outcome) error {
		return taker.ReviewDue(ctx, said.Hold, said.Area, said.Due.Time)
	},
	"k17.legal-hold.reviewed": func(ctx context.Context, taker Taker, said outcome) error {
		return taker.Met(ctx, obligations.ReviewLegalHold, string(said.Hold))
	},
}

// admission gives a taker what K04 tells about an admission: until when it lasts, and for an agent also
// whether it has to pass its tests again. One that has expired ends nothing here: nobody has renewed it in
// time.
func admission(ctx context.Context, taker Taker, said outcome) error {
	switch said.State {
	case "admitted":
		last, err := time.Parse(time.DateOnly, said.ValidUntil)
		if err != nil {
			return fmt.Errorf("last day of an admission: %w", err)
		}
		term := desk.Term{Admission: said.Admission, Entry: said.Entry, Ends: last.AddDate(0, 0, 1)}
		if err := taker.Lasts(ctx, term); err != nil {
			return err
		}
	case "revoked", "superseded":
		if err := taker.Withdrawn(ctx, said.Admission, said.Entry); err != nil {
			return err
		}
	}
	return revalidation(ctx, taker, said)
}

// revalidation gives a taker what K04 tells about an agent that has to pass its tests again. An admission
// that is only proposed, rejected or suspended says nothing about that.
func revalidation(ctx context.Context, taker Taker, said outcome) error {
	over := slices.Contains([]string{"admitted", "expired", "revoked", "superseded"}, said.State)
	blocked := said.State == "revalidation"
	if said.Kind != "agent" || !over && !blocked {
		return nil
	}
	return taker.Admitted(ctx, desk.Admission{
		Entry: said.Entry, Blocked: blocked, Incident: said.Incident, Over: over,
	})
}

// note gives a taker what an event says, if it is one of these. It can be a signal as well.
func note(ctx context.Context, taker Taker, event events.Event) error {
	take, known := outcomes[event.Type]
	if !known {
		return nil
	}
	said := outcome{at: event.Time.Time}
	if err := event.Decode(&said); err != nil {
		return err
	}
	return take(ctx, taker, said)
}
