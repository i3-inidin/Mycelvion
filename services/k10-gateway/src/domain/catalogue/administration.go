// Changes of the catalogue (K10 LLD 5.1): what is checked, and what evidence and other components
// learn about a change.

package catalogue

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// What a change is about, and the kinds of changes, as in the evidence type k10.catalogue.
const (
	objectProvider = "provider"
	objectModel    = "model"
	objectRules    = "routing_rule"

	kindAdded     = "added"
	kindChanged   = "changed"
	kindWithdrawn = "withdrawn"
	kindMeasured  = "measured"
)

const (
	// clockSkew is how far the clock of the quality runner may be ahead.
	clockSkew = time.Minute
	// freshness is the highest age of the sign-in of whoever does more than to withdraw something.
	freshness = 5 * time.Minute
)

// Base is what a change of an entry is based on.
type Base struct {
	// Revision is that of the entry as the person has seen it.
	Revision int
	// SignedIn is when they have signed in at the IDM.
	SignedIn time.Time
}

// Change is a change of one entry of the catalogue.
type Change struct {
	Object string
	// ID is that of the entry, for rules the area.
	ID       string
	Kind     string
	Revision int
	// Entry is the entry after the change; the evidence chain has its hash.
	Entry any
	// Events are told to the other components once the change is in effect.
	Events []Event
}

// Event is an event of k10.events.v1. Proven ones name the entry of the evidence chain.
type Event struct {
	Type   string
	Data   map[string]any
	Proven bool
}

// Records is the catalogue within one transaction. An entry that was read stays locked, so nobody
// else changes it before the transaction ends.
type Records interface {
	// Provider and Model return nil when there is no such entry.
	Provider(ctx context.Context, id string) (*Provider, error)
	Model(ctx context.Context, id string) (*Model, error)
	// Rules returns revision 0 for an area without rules.
	Rules(ctx context.Context, area wire.Area) (Rules, error)
	Names(ctx context.Context) (Names, error)

	// The Keep functions store an entry; revision 1 is a new one. An ID that is taken is
	// conflict.exists.
	KeepProvider(ctx context.Context, entry Provider) error
	KeepModel(ctx context.Context, entry Model) error
	KeepResult(ctx context.Context, model string, result Result) error
	KeepRules(ctx context.Context, rules Rules) error

	// Prove writes a change into the evidence chain. Without the proof the transaction must not take
	// effect (I-03).
	Prove(ctx context.Context, change Change) error
}

// Administration carries out changes. Whoever calls it has checked the right of the person before.
type Administration struct {
	problems *problem.Catalogue
}

// NewAdministration returns the administration with the errors of K10.
func NewAdministration(problems *problem.Catalogue) *Administration {
	return &Administration{problems}
}

// Freshly returns an error unless a person has signed in a short time ago. Whoever finds a computer that somebody
// has left alone can then send nothing to a provider of their own. To take something out of use does not need it:
// that must never wait.
func (a *Administration) Freshly(signedIn time.Time) error {
	if age := time.Since(signedIn); age > freshness {
		return a.problems.New("forbidden.sign_in_age",
			problem.WithCause(fmt.Errorf("the person has signed in %s ago", age.Round(time.Second))))
	}
	return nil
}

// AddProvider adds a provider.
func (a *Administration) AddProvider(ctx context.Context, records Records, entry Provider) (*Provider, error) {
	entry.Revision = 1
	return a.keepProvider(ctx, records, entry, kindAdded)
}

// ChangeProvider replaces a provider as long as it still has the revision that the person has seen.
func (a *Administration) ChangeProvider(
	ctx context.Context, records Records, entry Provider, on Base,
) (*Provider, error) {
	before, err := records.Provider(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, a.problems.New("invalid.not_found")
	}
	if before.Revision != on.Revision {
		return nil, a.problems.New("conflict.revision")
	}
	if err := a.remains(before.fixed(), entry.fixed()); err != nil {
		return nil, err
	}
	if !before.onlyWithdrawnBy(entry) {
		if err := a.Freshly(on.SignedIn); err != nil {
			return nil, err
		}
	}
	entry.Revision = on.Revision + 1
	return a.keepProvider(ctx, records, entry, kindOf(before.State, entry.State))
}

// keepProvider checks, stores and proves a provider. To withdraw one works whatever is wrong with its entry.
func (a *Administration) keepProvider(
	ctx context.Context, records Records, entry Provider, kind string,
) (*Provider, error) {
	if entry.State == "" {
		entry.State = Available
	}
	if fault := entry.fault(); fault != "" && kind != kindWithdrawn {
		return nil, a.unfit(fault)
	}
	if err := records.KeepProvider(ctx, entry); err != nil {
		return nil, err
	}
	return &entry, records.Prove(ctx, Change{
		Object: objectProvider, ID: entry.ID, Kind: kind, Revision: entry.Revision, Entry: entry,
		Events: []Event{{"k10.provider.changed", map[string]any{"provider": entry.ID, "state": entry.State}, true}},
	})
}

// AddModel adds a model. It has no quality results yet, so only a rule or a call that names it can
// choose it (K10 LLD 5).
func (a *Administration) AddModel(ctx context.Context, records Records, entry Model) (*Model, error) {
	entry.Revision = 1
	return a.keepModel(ctx, records, entry, kindAdded)
}

// ChangeModel replaces a model as long as it still has the revision that the person has seen.
func (a *Administration) ChangeModel(
	ctx context.Context, records Records, entry Model, on Base,
) (*Model, error) {
	before, err := records.Model(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, a.problems.New("invalid.not_found")
	}
	if before.Revision != on.Revision {
		return nil, a.problems.New("conflict.revision")
	}
	if err := a.remains(before.fixed(), entry.fixed()); err != nil {
		return nil, err
	}
	if !before.onlyWithdrawnBy(entry) {
		if err := a.Freshly(on.SignedIn); err != nil {
			return nil, err
		}
	}
	entry.Revision = on.Revision + 1
	return a.keepModel(ctx, records, entry, kindOf(before.State, entry.State))
}

// keepModel checks, stores and proves a model. State and results are what the catalogue knows, not
// what the administrator sent.
func (a *Administration) keepModel(
	ctx context.Context, records Records, entry Model, kind string,
) (*Model, error) {
	if fault := entry.fault(); fault != "" {
		return nil, a.unfit(fault)
	}
	provider, err := records.Provider(ctx, entry.Provider)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, a.unfit("the provider is not in the catalogue")
	}
	if err := records.KeepModel(ctx, entry); err != nil {
		return nil, err
	}
	kept, err := records.Model(ctx, entry.ID)
	if err != nil {
		return nil, err
	}
	return kept, records.Prove(ctx, Change{
		Object: objectModel, ID: kept.ID, Kind: kind, Revision: kept.Revision, Entry: kept,
		Events: []Event{kept.event()},
	})
}

// Record adds the result of a test set. The routing uses it from then on, so it is a change of the
// model like any other.
func (a *Administration) Record(ctx context.Context, records Records, model string, result Result) (*Model, error) {
	before, err := records.Model(ctx, model)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, a.problems.New("invalid.not_found")
	}
	if result.MeasuredAt.After(time.Now().Add(clockSkew)) {
		return nil, a.unfit("measured_at lies ahead")
	}
	newest := before.newest(result.Task)
	if result.Version != before.Version || newest != nil && !result.MeasuredAt.After(newest.MeasuredAt.Time) {
		return nil, a.problems.New("conflict.revision")
	}
	if err := records.KeepResult(ctx, model, result); err != nil {
		return nil, err
	}
	next := *before
	next.Revision++
	if err := records.KeepModel(ctx, next); err != nil {
		return nil, err
	}
	kept, err := records.Model(ctx, model)
	if err != nil {
		return nil, err
	}
	events := []Event{{"k10.model.quality", map[string]any{
		"model": model, "test_set": result.TestSet, "scores": map[string]float64{result.Task: result.Score},
	}, false}}
	if kept.State != before.State {
		events = append(events, kept.event())
	}
	return kept, records.Prove(ctx, Change{
		Object: objectModel, ID: model, Kind: kindMeasured, Revision: kept.Revision, Entry: kept, Events: events,
	})
}

// ReplaceRules replaces the rules of an area as long as they still have the given revision.
func (a *Administration) ReplaceRules(
	ctx context.Context, records Records, next Rules, revision int,
) (*Rules, error) {
	before, err := records.Rules(ctx, next.Area)
	if err != nil {
		return nil, err
	}
	if before.Revision != revision {
		return nil, a.problems.New("conflict.revision")
	}
	known, err := records.Names(ctx)
	if err != nil {
		return nil, err
	}
	if fault := next.fault(known); fault != "" {
		return nil, a.unfit(fault)
	}
	next.Revision = revision + 1
	if err := records.KeepRules(ctx, next); err != nil {
		return nil, err
	}
	kind := kindChanged
	if revision == 0 {
		kind = kindAdded
	}
	return &next, records.Prove(ctx, Change{
		Object: objectRules, ID: string(next.Area), Kind: kind, Revision: next.Revision, Entry: next.List,
		Events: []Event{{"k10.rules.changed", map[string]any{"area": next.Area, "revision": next.Revision}, true}},
	})
}

// remains refuses a change that would make another provider or model of an entry. K04 knows an entry by its ID
// only, so everything that was admitted for the old one would hold for the new one (K10 LLD 5.1).
func (a *Administration) remains(before, next [][2]string) error {
	if field := replaced(before, next); field != "" {
		return a.problems.New("conflict.needs_new_entry", problem.WithDetail(field+" of an entry cannot change"))
	}
	return nil
}

// unfit refuses an entry and says why; the reasons name fields and never what somebody wrote in them.
func (a *Administration) unfit(reason string) error {
	return a.problems.New("invalid.request", problem.WithDetail(reason))
}

// event is what other components learn about a model.
func (m Model) event() Event {
	return Event{"k10.model.changed", map[string]any{"model": m.ID, "state": m.State}, true}
}

// kindOf returns withdrawn for a change that takes an entry out of use.
func kindOf(before, after State) string {
	if after == Withdrawn && before != Withdrawn {
		return kindWithdrawn
	}
	return kindChanged
}
