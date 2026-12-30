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
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/config"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// bodyLimit is the size of a question: 1,000 documents with about a hundred groups of readers each.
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
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	settings := config.Read(base.Settings)
	source := identity.NewFacts(kernel.Client(identity.Provider(settings.FactsAddress)), base.Catalogue)
	people := facts.NewCache(source.About)
	if err := identity.Watch(bus, people); err != nil {
		return nil, err
	}
	engine, rules, err := shipped()
	if err != nil {
		return nil, err
	}
	follower := kernel.Halts(false)
	engine.Facts, engine.Halts = people, halts.State{Follower: follower}
	engine.Evidence, engine.Alarm = journal.Journal{Chain: kernel.Evidence()}, alarm(base.Log)
	answers := api.Answers{Decider: engine, Catalogues: engine.Catalogues.Text, Health: func() api.Health {
		return api.Health{State: state(base.Health.Report()), PolicyVersion: rules.Version, FactsAge: people.Age()}
	}}
	guarded := kernel.Guarded(follower, answers.Provided())
	guarded.BodyLimit = bodyLimit
	return base.Serve(guarded)
}

// shipped returns an engine with what the product release brings, and the rules in force. A feature
// counts as off, because nothing asks K18 for its state yet (ADR-0028).
func shipped() (*decision.Engine, *policy.Combination, error) {
	product, err := policy.ReadShipped()
	if err != nil {
		return nil, nil, err
	}
	rules, err := product.Combine(nil, func(string) bool { return false })
	if err != nil {
		return nil, nil, err
	}
	catalogues, err := catalogue.ReadShipped()
	if err != nil {
		return nil, nil, err
	}
	return &decision.Engine{
		Schema: product.Schema, Catalogues: catalogues, Rules: policy.Everywhere{Rules: rules},
	}, rules, nil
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
