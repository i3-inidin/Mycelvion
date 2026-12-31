// Package intake brings K21 what other components notice: it follows their events and makes signals of
// them (K21 LLD 1). Every event comes again until K21 has kept its signal, so nothing is lost while the
// database is away.
package intake

import (
	"context"
	_ "embed"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

var (
	//go:embed generated/k02.events.v1.json
	identityText []byte
	//go:embed generated/k04.events.v1.json
	registryText []byte
	//go:embed generated/k05.events.v1.json
	assistantText []byte
	//go:embed generated/k06.events.v1.json
	runtimeText []byte
	//go:embed generated/k08.events.v1.json
	testText []byte
	//go:embed generated/k09.events.v1.json
	knowledgeText []byte
	//go:embed generated/k10.events.v1.json
	modelText []byte
	//go:embed generated/k11.events.v1.json
	actionText []byte
	//go:embed generated/k12.events.v1.json
	learningText []byte
	//go:embed generated/k13.events.v1.json
	evidenceText []byte
	//go:embed generated/k14.events.v1.json
	haltText []byte
	//go:embed generated/k15.events.v1.json
	qualityText []byte
	//go:embed generated/k20.events.v1.json
	guardianText []byte
)

// The contracts of the events that K21 follows. That of K17 comes with libs/go-privacy.
var (
	Identity  = contract.MustLoad(identityText)
	Registry  = contract.MustLoad(registryText)
	Assistant = contract.MustLoad(assistantText)
	Runtime   = contract.MustLoad(runtimeText)
	Tests     = contract.MustLoad(testText)
	Knowledge = contract.MustLoad(knowledgeText)
	Models    = contract.MustLoad(modelText)
	Actions   = contract.MustLoad(actionText)
	Learning  = contract.MustLoad(learningText)
	Evidence  = contract.MustLoad(evidenceText)
	Halts     = contract.MustLoad(haltText)
	Quality   = contract.MustLoad(qualityText)
	Guardians = contract.MustLoad(guardianText)
)

// Follows are the subjects with everything that can be a signal, or that tells what has become of a
// consequence or what people have to do.
var Follows = []transport.Follow{
	{Provider: Identity, Subject: "mycelvion.k02.delegations"},
	{Provider: Identity, Subject: "mycelvion.k02.standing-orders"},
	{Provider: Identity, Subject: "mycelvion.k02.task-plans"},
	{Provider: Identity, Subject: "mycelvion.k02.findings"},
	{Provider: Registry, Subject: "mycelvion.k04.admissions"},
	{Provider: Assistant, Subject: "mycelvion.k05.findings"},
	{Provider: Runtime, Subject: "mycelvion.k06.triggers"},
	{Provider: Tests, Subject: "mycelvion.k08.revalidations"},
	{Provider: Knowledge, Subject: "mycelvion.k09.findings"},
	{Provider: Models, Subject: "mycelvion.k10.findings"},
	{Provider: Actions, Subject: "mycelvion.k11.findings"},
	{Provider: Learning, Subject: "mycelvion.k12.failures"},
	{Provider: Evidence, Subject: "mycelvion.k13.state"},
	{Provider: Halts, Subject: "mycelvion.k14.halts"},
	{Provider: Quality, Subject: "mycelvion.k15.findings"},
	{Provider: privacy.Events, Subject: "mycelvion.k17.legal-holds"},
	{Provider: Guardians, Subject: "mycelvion.k20.verdicts"},
	{Provider: Guardians, Subject: "mycelvion.k20.probes"},
}

// Taker takes what others tell. After an error it comes again.
type Taker interface {
	Take(ctx context.Context, signal signals.Signal) error
	// Halted takes that a halt is in force again, or that somebody has released it.
	Halted(ctx context.Context, halt wire.ID, inForce bool) error
	// Admitted takes that an agent has to pass its tests again, or that this is over.
	Admitted(ctx context.Context, said desk.Admission) error
	// Lasts takes until when an admission lasts, and Withdrawn that it has ended before.
	Lasts(ctx context.Context, term desk.Term) error
	Withdrawn(ctx context.Context, admission, entry wire.ID) error
	// Passed takes that an agent has passed its tests.
	Passed(ctx context.Context, incident, entry wire.ID, passed time.Time) error
	// ReviewDue takes that the review date of a legal hold has passed.
	ReviewDue(ctx context.Context, hold wire.ID, area wire.Area, due time.Time) error
	// Met takes that something has been done that had to be done.
	Met(ctx context.Context, kind obligations.Kind, reference string) error
	// Reassigned takes that somebody answers for an agent again.
	Reassigned(ctx context.Context, agent wire.Pseudonym) error
}

// Follow gives a taker the signal of every event, or what it says about a consequence. Each event is
// handled in a run of K21's own; the run in which something happened is part of the signal.
func Follow(bus *events.Bus, taker Taker) error {
	handle := func(ctx context.Context, event events.Event) error {
		ctx, cancel := callctx.With(ctx, callctx.NewCall(incidents.Purpose))
		defer cancel()
		if err := note(ctx, taker, event); err != nil {
			return err
		}
		signal, err := read(event)
		if err != nil || signal == nil {
			return err
		}
		return taker.Take(ctx, *signal)
	}
	for _, each := range Follows {
		if err := bus.Follow(each.Provider, each.Subject, handle); err != nil {
			return err
		}
	}
	return nil
}
