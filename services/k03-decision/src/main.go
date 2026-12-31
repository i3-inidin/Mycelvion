// Command k03-decision: decides who may do what to which resource, and records every decision.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/halts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/signatures"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/switches"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/config"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/provenance"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/review"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/rollout"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/shadow"
)

// bodyLimit is the size of the largest question: 1,000 documents with about a hundred groups of readers
// each. A policy set with its tests has room in it as well.
const bodyLimit = 4 << 20

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit. The other components know it by the number of K03.
func component() unit.Component {
	return unit.Component{Workload: "k03", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	known, err := know(base, kernel, bus)
	if err != nil {
		return nil, err
	}
	switched, err := switches.Connect(base, bus)
	if err != nil {
		return nil, err
	}
	product, err := unpack(switched)
	if err != nil {
		return nil, err
	}
	kept, err := product.follow(ctx, base, kernel, bus)
	if err != nil {
		return nil, err
	}
	engine, follower := product.engine, kernel.Halts(false)
	written := journal.Journal{Chain: kernel.Evidence()}
	engine.Facts, engine.Agents, engine.Admissions = known.people, known.agents, known.admissions
	engine.Halts, engine.Evidence, engine.Alarm = halts.State{Follower: follower}, written, alarm(base.Log)
	engine.Comparer = decision.NewComparer(product.shadows, known.people)
	base.Go("comparisons with versions in shadow mode", engine.Comparer.Run)
	product.administration.Evidence = written
	answers := api.Answers{
		Decider: engine, Catalogues: engine.Catalogues.Text, Policies: product.administration, Once: kept.Once,
		Reviews: &review.Reviews{Chain: journal.Past{Written: kernel.Written()}, Decider: engine},
		Health: func() api.Health {
			return api.Health{
				State: state(base.Health.Report()), PolicyVersion: product.book.Version(),
				FactsAge: max(known.people.Age(), known.agents.Age()),
			}
		},
	}
	guarded := kernel.Guarded(follower, answers.Provided())
	guarded.BodyLimit = bodyLimit
	return base.Serve(guarded)
}

// knowledge is what the unit remembers for a short time of K02 and K04.
type knowledge struct {
	people     *facts.Cache
	agents     *facts.Agents
	admissions *facts.Admissions
}

// know connects the facts of K02 and the admissions of K04 with the events that make them outdated.
func know(base *unit.Base, kernel *trust.Kernel, bus *events.Bus) (knowledge, error) {
	settings := config.Read(base.Settings)
	directory := identity.NewFacts(kernel.Client(identity.Provider(settings.FactsAddress)), base.Catalogue)
	admitted := registry.New(kernel.Client(registry.Provider(settings.RegistryAddress)))
	known := knowledge{
		people: facts.NewCache(directory.About), agents: facts.NewAgents(directory),
		admissions: facts.NewAdmissions(admitted.Check),
	}
	return known, errors.Join(
		identity.Watch(bus, known.people, known.agents), registry.Watch(bus, known.admissions))
}

// release is what the product release brings: an engine, the rules in force, which are the shipped ones
// at first, and the administration of those that areas add. All of them still need their connections.
type release struct {
	engine         *decision.Engine
	administration *lifecycle.Administration
	book           *rollout.Book
	// shadows are the versions in shadow mode, beside the rules in force.
	shadows *shadow.Versions
}

// follow connects the rules in force with the database, where the instances of the unit agree on them, and
// with the evidence chain, which says whether they are the right ones.
func (r *release) follow(
	ctx context.Context, base *unit.Base, kernel *trust.Kernel, bus *events.Bus,
) (*postgres.Policies, error) {
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	steps := journal.NewEvents(database, bus, base.Log)
	steps.Attach(base)
	kept := postgres.NewPolicies(database, base.Catalogue, steps)
	signer := signatures.Signer{Keys: kernel.Keys(false)}
	history := provenance.New(journal.NewProofs(kernel.Evidence(), kernel.Written()), signer, older(base.Log))
	instance := rollout.NewInstance(rollout.Parts{
		Store: kept, Proofs: history, Checker: r.administration.Checker, Book: r.book,
		Notice: unfollowed(base.Log),
	})
	if err := base.Await(ctx, "rules in force", instance.Start); err != nil {
		return nil, err
	}
	base.Log.Info("follows the rules in force", "id", instance.ID())
	base.Go("rules in force", instance.Run)
	database.Last(instance.Leave)
	base.Health.Add("rules in force", r.book.Current)
	base.Health.AddNotice("rules of areas", r.book.Failures)
	base.Health.AddNotice("rules without effect", r.book.Overruled)
	base.Health.AddNotice("comparison with the evidence chain", r.book.Uncompared)
	r.administration.Store, r.administration.Proofs = kept, history
	r.administration.Instances, r.administration.Signer = instance, signer
	r.shadows = shadow.NewVersions(kept, r.administration.Checker, r.administration.Switches)
	base.Go("versions in shadow mode", r.shadows.Run)
	database.Last(r.shadows.Finish)
	base.Health.AddNotice("versions in shadow mode", r.shadows.Failure)
	return kept, nil
}

// unpack reads and checks the content of the product release. Which of its rules apply depends on the
// operator features that are on.
func unpack(switched *switches.Switches) (*release, error) {
	product, err := policy.ReadShipped()
	if err != nil {
		return nil, err
	}
	catalogues, err := catalogue.ReadShipped()
	if err != nil {
		return nil, err
	}
	checker, err := lifecycle.NewChecker(product, switched.Enforced)
	if err != nil {
		return nil, err
	}
	sets, err := product.With()
	if err != nil {
		return nil, err
	}
	book := rollout.NewBook(sets, switched)
	engine := &decision.Engine{Schema: product.Schema, Catalogues: catalogues, Rules: book}
	return &release{engine: engine, book: book, administration: &lifecycle.Administration{
		Shipped: product, Checker: checker, Decider: engine, Rules: book, Switches: switched,
	}}, nil
}

// state says in one word how the unit is. One that is not ready halts, and decides at most what the shipped rules
// decide alone. One with a notice, e.g. without the event transport, still decides everything.
func state(report unit.Report) string {
	switch {
	case !report.Ready:
		return "halted"
	case len(report.Notices) > 0:
		return "degraded"
	}
	return "ready"
}

// unfollowed reports when the instance cannot follow the rules in force, and when it can again. Somebody who
// has changed the store is another matter than a neighbour that does not answer.
func unfollowed(log *slog.Logger) func(err error) {
	return func(err error) {
		switch {
		case err == nil:
			log.Info("the rules in force are confirmed again")
		case errors.Is(err, lifecycle.ErrUnproven):
			log.Error("policy sets are not those of the evidence chain, and their areas halt", "error", err)
		default:
			log.Warn("the rules in force are not confirmed", "error", err)
		}
	}
}

// older reports a version that people have put into force before the evidence chain has lost entries. The store
// can have lost the same, and then nothing else shows that another version should be in force.
func older(log *slog.Logger) provenance.Tell {
	return func(version lifecycle.Version, since uint64) {
		log.Warn("the evidence chain has lost entries, look whether this is still the right version of the area",
			"area", string(version.Area), "reason",
			fmt.Sprintf("version %d of %s is in force since epoch %d", version.Number, version.Set, since))
	}
}

// alarm reports a rule that cannot be evaluated: it denies until somebody changes it. The cause can
// name people, so it stays out of the log.
func alarm(log *slog.Logger) decision.Alarm {
	return func(ctx context.Context, fault policy.Fault, version string) {
		call, _ := callctx.From(ctx)
		log.Error("a rule cannot be evaluated and denies", "rule", fault.Rule, "policy_version", version,
			"run", string(call.Run))
	}
}
