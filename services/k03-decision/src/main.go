// Command k03-decision: decides who may do what to which resource, and records every decision.
package main

import (
	"context"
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
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/config"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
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

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	people, err := know(base, kernel, bus)
	if err != nil {
		return nil, err
	}
	product, err := unpack()
	if err != nil {
		return nil, err
	}
	engine, follower := product.engine, kernel.Halts(false)
	written := journal.Journal{Chain: kernel.Evidence()}
	engine.Facts, engine.Halts = people, halts.State{Follower: follower}
	engine.Evidence, engine.Alarm = written, alarm(base.Log)
	kept, err := keep(ctx, base, bus)
	if err != nil {
		return nil, err
	}
	product.administration.Store, product.administration.Evidence = kept, written
	answers := api.Answers{
		Decider: engine, Catalogues: engine.Catalogues.Text, Policies: product.administration, Once: kept.Once,
		Health: func() api.Health {
			return api.Health{
				State: state(base.Health.Report()), PolicyVersion: product.rules.Version, FactsAge: people.Age(),
			}
		},
	}
	guarded := kernel.Guarded(follower, answers.Provided())
	guarded.BodyLimit = bodyLimit
	return base.Serve(guarded)
}

// know connects the facts of K02 with the events that make them outdated.
func know(base *unit.Base, kernel *trust.Kernel, bus *events.Bus) (*facts.Cache, error) {
	settings := config.Read(base.Settings)
	source := identity.NewFacts(kernel.Client(identity.Provider(settings.FactsAddress)), base.Catalogue)
	people := facts.NewCache(source.About)
	return people, identity.Watch(bus, people)
}

// keep connects the policy sets of areas with the database and the event transport.
func keep(ctx context.Context, base *unit.Base, bus *events.Bus) (*postgres.Policies, error) {
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	steps := journal.NewEvents(database, bus, base.Log)
	steps.Attach(base)
	return postgres.NewPolicies(database, base.Catalogue, steps), nil
}

// release is what the product release brings: an engine with the shipped rules, and the administration
// of those that areas add. Both still need their connections.
type release struct {
	engine         *decision.Engine
	administration *lifecycle.Administration
	rules          *policy.Combination
}

// unpack reads and checks the content of the product release. A feature counts as off, because nothing
// asks K18 for its state yet (ADR-0028).
func unpack() (*release, error) {
	product, err := policy.ReadShipped()
	if err != nil {
		return nil, err
	}
	rules, err := product.Combine(nil, func(string) bool { return false })
	if err != nil {
		return nil, err
	}
	catalogues, err := catalogue.ReadShipped()
	if err != nil {
		return nil, err
	}
	checker, err := lifecycle.NewChecker(product)
	if err != nil {
		return nil, err
	}
	engine := &decision.Engine{
		Schema: product.Schema, Catalogues: catalogues, Rules: policy.Everywhere{Rules: rules},
	}
	return &release{engine: engine, rules: rules, administration: &lifecycle.Administration{
		Shipped: product, Checker: checker, Decider: engine, Rules: engine.Rules,
	}}, nil
}

// state says in one word how the unit is: a unit that is not ready halts every question, and one with
// a notice, e.g. without the event transport, still decides.
func state(report unit.Report) string {
	switch {
	case !report.Ready:
		return "halted"
	case len(report.Notices) > 0:
		return "degraded"
	}
	return "ready"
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
