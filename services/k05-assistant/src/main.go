// Command k05-assistant: answers questions of people and agents from sources it has checked.
package main

import (
	"context"
	"maps"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/schedule"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/experience"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/reports"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/requests"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/config"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/line"
)

const (
	// others is how many requests that are no questions the unit takes at a time.
	others = 256
	// holdTime bounds a question to K17 about legal holds. A person who deletes a conversation waits for it.
	holdTime = 2 * time.Second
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
	bus      *events.Bus
	database *store.Store
	halts    server.Gate
	journal  *journal.Journal
	kept     *postgres.Store
	memory   *experience.Memory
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
	made.endLostQuestions(base, gate)
	if err := made.followDeletions(base, gate, chosen); err != nil {
		return nil, err
	}
	desk, err := made.openDesk(base, gate, chosen)
	if err != nil {
		return nil, err
	}
	handlers := api.Conversations(made.kept, made.finisher, base.Log)
	maps.Copy(handlers, api.Exports(desk))
	maps.Copy(handlers, made.questions(ctx, base, gate, chosen))
	maps.Copy(handlers, api.Ratings(made.kept, made.memory, base.Log))
	maps.Copy(handlers, api.Health(base.Health.Report))
	settings := made.kernel.Guarded(gate, server.Provided{Contract: api.Assistant, Handlers: handlers})
	// A question keeps its request while it waits and while it is answered. The line bounds both, and it is
	// the only one that sends a question away.
	settings.InFlight = others + chosen.Answers + chosen.Waiting
	settings.Streams = others + chosen.Answers
	return base.Serve(settings)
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
	database, err := store.Open(ctx, base, steps, "", privacy.Tables())
	if err != nil {
		return nil, err
	}
	office := privacy.Provider(chosen.PrivacyAddress)
	office.Timeout = holdTime
	holds, err := privacy.NewHolds(base.Name.Component, kernel.Client(office))
	if err != nil {
		return nil, err
	}
	made := &parts{kernel: kernel, bus: bus, database: database, halts: kernel.Halts(false)}
	made.journal = journal.New(kernel.Evidence(), kernel.Written(), base.Catalogue)
	announcer := announcements.New(database, bus, base.Log)
	announcer.Attach(base)
	made.kept = postgres.New(database, kernel.Keys(false), announcer, chosen.Questions)
	made.memory = experience.New(kernel.Client(experience.Provider(chosen.MemoryAddress)), base.Catalogue)
	made.finisher = endings.New(made.kept, holds, made.journal, chosen.Retention)
	return made, nil
}

// runRecords names the part that tells K12 about the runs of answers.
const runRecords = "run records"

// questions returns the operations with which somebody asks, and what answers them. The context is that of
// the unit.
func (p *parts) questions(
	ctx context.Context, base *unit.Base, gate server.Gate, chosen config.Config,
) server.Handlers {
	waiting := line.New(chosen.Answers, chosen.Waiting)
	inLine := base.Telemetry.Gauge("questions.waiting", "{question}")
	base.Telemetry.Before(func() { inLine.Set(float64(waiting.Waiting())) })
	records := experience.NewRecords(p.memory, base.Log)
	base.Go(runRecords, records.Send)
	base.Health.AddNotice(runRecords, records.Fault)
	return api.Questions(api.Desk{
		Dialogues: p.kept, Line: waiting, Gate: gate, Time: chosen.AnswerTime, Stopping: ctx,
		Assistant: asking.New(asking.Parts{
			Models:  models.New(p.kernel.Client(models.Provider(chosen.ModelsAddress))),
			Library: knowledge.New(p.kernel.Client(knowledge.Provider(chosen.KnowledgeAddress))),
			Memory:  p.memory, Classes: p.kernel.Catalogues(), Chain: p.journal,
			Reports: reports.New(base.Telemetry, base.Log, base.Catalogue), Runs: records,
		}),
	})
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

// endLostQuestions starts the search for questions whose instance has died.
func (p *parts) endLostQuestions(base *unit.Base, gate server.Gate) {
	const name = "lost questions"
	counter := base.Telemetry.Counter("questions.lost", "{question}")
	finder := lost.New(p.kept, journal.Questions{Journal: p.journal}, journal.Patience)
	schedule.New(base, gate).Repeat(schedule.Work{
		Name: name, Purpose: "operations", Do: func(ctx context.Context) error {
			found, err := finder.Round(ctx)
			for _, each := range found.Closed {
				counter.Add(1)
				base.Log.Warn("a question had no end, because its instance has died", "run", each.Run)
			}
			for _, each := range found.Taken {
				base.Log.Warn("a question that seemed to have no end has one", "run", each.Run)
			}
			return err
		},
	}, finder.Pause())
	base.Health.AddNotice(name, finder.Fault)
}

// followDeletions starts the work on what nobody can cite any more: no kept answer may rest on it.
func (p *parts) followDeletions(base *unit.Base, gate server.Gate, chosen config.Config) error {
	const name, comparing, missing = "deletions of K09", "comparison with K09", "sources unknown to K09"
	log := knowledge.NewLog(p.kernel.Client(knowledge.Provider(chosen.KnowledgeAddress)))
	cleaner := deletions.New(p.kept, log, p.journal, failures.Passing)
	comparison := deletions.NewComparison(p.kept, log, p.journal, failures.Passing, chosen.ComparisonPause)
	cleaner.Restored = comparison.Hurry
	schedule.New(base, gate).Repeat(schedule.Work{
		Name: name, Purpose: knowledge.DeletionPurpose, Do: cleaner.Round,
	}, chosen.DeletionPause)
	base.Health.AddNotice(name, cleaner.Fault)
	// It says itself when it is due, so that one that has failed does not wait for its own long pause.
	schedule.New(base, gate).Repeat(schedule.Work{
		Name: comparing, Purpose: knowledge.DeletionPurpose, Do: comparison.Round,
	}, chosen.DeletionPause)
	base.Health.AddNotice(comparing, comparison.Fault)
	base.Health.AddNotice(missing, comparison.Missing)
	return knowledge.FollowStatements(p.bus, p.kept.Note)
}

// openDesk lets the unit carry out what K17 asks for people.
func (p *parts) openDesk(base *unit.Base, gate server.Gate, chosen config.Config) (*requests.Desk, error) {
	desk := &requests.Desk{Kept: p.kept, Proofs: p.journal, Gate: gate}
	return desk, desk.Open(base, privacy.Parts{
		Calls:    p.kernel.Client(privacy.Provider(chosen.PrivacyAddress)),
		Database: p.database, Bus: p.bus, Own: api.Assistant,
	})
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
