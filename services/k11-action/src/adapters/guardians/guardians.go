// Package guardians hears from K20 which actions its guardians have stopped (K11 LLD 4; contract
// k20.events.v1). Such an event is the only proof that a blocked action has not reached its tool.
package guardians

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// Verdicts is the subject of k20.events.v1 with what guardians have stopped.
const Verdicts = "mycelvion.k20.verdicts"

// blocked is the event about one of them.
const blocked = "k20.blocked"

//go:embed generated/k20.events.v1.json
var eventsText []byte

// Events are what K20 tells the others.
var Events = contract.MustLoad(eventsText)

// Executions keeps what guardians say; postgres.Executions does.
type Executions interface {
	Blocked(ctx context.Context, said execution.Block) error
}

// verdict is what K11 reads of an event.
type verdict struct {
	Guardian string  `json:"guardian"`
	Reason   string  `json:"reason"`
	Token    wire.ID `json:"token"`
	// NothingSent says that the guardian has sent no request with the token to its tool and never will.
	NothingSent bool `json:"nothing_sent"`
}

// Follow keeps what guardians say. One instance of the unit gets an event, and it comes again until it is
// written down.
func Follow(bus *events.Bus, executions Executions, log *slog.Logger) error {
	return bus.Follow(Events, Verdicts, func(ctx context.Context, event events.Event) error {
		return take(ctx, event, executions, log)
	})
}

// take handles one event. An error means that it has to come again, and the later ones wait for it. So what a
// repeat does not change is for the log.
func take(ctx context.Context, event events.Event, executions Executions, log *slog.Logger) error {
	if event.Type != blocked {
		return nil
	}
	var said verdict
	if err := event.Decode(&said); err != nil {
		return err
	}
	if said.Token == "" || !said.NothingSent {
		// The request may have reached the tool before, or nobody knows whose it was.
		return nil
	}
	about := []any{"guardian", said.Guardian, "token", said.Token, "event", event.ID}
	if !isAboutActions(said.Reason) {
		log.ErrorContext(ctx, "a guardian names a reason that no action can have",
			append(about, "reason", said.Reason)...)
		return nil
	}
	err := executions.Blocked(ctx,
		execution.Block{Token: said.Token, Guardian: said.Guardian, Reason: said.Reason})
	switch {
	case errors.Is(err, declaration.ErrUnknown):
		log.WarnContext(ctx, "a guardian has stopped an action token that K11 does not know", about...)
		return nil
	case errors.Is(err, execution.ErrContradiction):
		log.ErrorContext(ctx, "an outcome is in doubt", append(about, "error", err)...)
		return nil
	case errors.Is(err, execution.ErrFollowed):
		log.InfoContext(ctx, "a guardian has spoken too late", append(about, "error", err)...)
		return nil
	}
	return err
}

// isAboutActions reports whether h.execution can name a reason. Any other one would keep the outcome from being
// proven. Templates, for example, are for the code messages of K01, which have no action token (K20 LLD 2.4).
func isAboutActions(reason string) bool {
	executed, known := evidence.Types.EvidenceType("h.execution")
	fields, err := json.Marshal(map[string]string{"block_reason": reason})
	return known && err == nil && executed.CheckFields(fields) == nil
}
