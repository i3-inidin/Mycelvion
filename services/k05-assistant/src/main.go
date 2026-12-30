// Command k05-assistant: answers questions of people and agents from sources it has checked.
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/privacy"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/schedule"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/config"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k05", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the unit consists of.
type parts struct {
	kernel   *trust.Kernel
	halts    server.Gate
	kept     *postgres.Store
	finisher *endings.Finisher
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	made, err := connect(ctx, base, chosen)
	if err != nil {
		return nil, err
	}
	gate := endGate{made.halts, made.finisher}
	made.endConversations(base, gate, chosen.DeletionPause)
	return base.Serve(made.kernel.Guarded(gate, server.Provided{
		Contract: api.Assistant, Handlers: api.Conversations(made.kept, made.finisher, base.Log),
	}))
}

// connect builds the parts from the settings of the unit.
func connect(ctx context.Context, base *unit.Base, chosen config.Config) (*parts, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	steps, err := postgres.Migrations()
	if err != nil {
		return nil, err
	}
	database, err := store.Open(ctx, base, steps, "")
	if err != nil {
		return nil, err
	}
	made := &parts{kernel: kernel, halts: kernel.Halts(false)}
	announcer := announcements.New(database, bus, base.Log)
	announcer.Attach(base)
	made.kept = postgres.New(database, kernel.Keys(false), announcer, chosen.Questions)
	office := privacy.New(kernel.Client(privacy.Provider(chosen.PrivacyAddress)))
	chain := journal.New(kernel.Evidence(), kernel.Written(), base.Catalogue)
	made.finisher = endings.New(made.kept, office, chain, chosen.Retention)
	return made, nil
}

// endConversations starts the work on conversations that have ended. First comes what a restored database
// has lost; the rounds wait behind the gate until that is done.
func (p *parts) endConversations(base *unit.Base, gate server.Gate, pause time.Duration) {
	schedule.New(base, p.halts).Once(schedule.Work{
		Name: "evidence of ended conversations", Purpose: "operations", Do: func(ctx context.Context) error {
			repeated, err := p.finisher.Repeat(ctx)
			if repeated > 0 {
				base.Log.Warn("the database had conversations that have ended", "count", repeated)
			}
			return err
		},
	})
	schedule.New(base, gate).Repeat(schedule.Work{
		Name: "ended conversations", Purpose: privacy.Purpose, Do: p.finisher.Round,
	}, pause)
	base.Health.Add("evidence of ended conversations", p.finisher.Repeated)
	base.Health.AddNotice("ended conversations", p.finisher.Fault)
	left := base.Telemetry.Gauge("conversations.ended", "{conversation}")
	base.Telemetry.Before(func() { left.Set(float64(p.finisher.Left())) })
}

// endGate is closed during a halt, and until the unit knows which conversations have ended.
type endGate struct {
	halts    server.Gate
	finisher *endings.Finisher
}

// Check implements server.Gate.
func (g endGate) Check(call callctx.Call) *problem.Problem {
	if closed := g.halts.Check(call); closed != nil {
		return closed
	}
	if err := g.finisher.Repeated(); err != nil {
		return api.Catalogue.New("halted.evidence", problem.WithCause(err))
	}
	return nil
}
