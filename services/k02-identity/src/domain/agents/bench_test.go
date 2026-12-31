// The bench of the tests: the agents of one area, in which K03 and K04 say what the test wants.

package agents_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

const (
	day = 24 * time.Hour

	works wire.Area = "works"

	// owner and overseer answer for the agents of the tests, other is active in the area as well.
	owner    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	overseer wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	other    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
	gone     wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp44"

	agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp45"
	entry wire.ID        = "0192f0c1-2c5e-7d10-8a42-0c1d2e3f4a5b"
)

// errSilent is what everybody gets while K03 and K04 do not answer.
var errSilent = errors.New("no answer")

// bench plays everything that the rules work with.
type bench struct {
	*agents.Agents

	t *testing.T
	// entitled is what K03 allows whoever asks.
	entitled []agents.Action
	// silent says that K03 and K04 do not answer.
	silent    bool
	admission agents.Admission
	// asked are the questions to K03, happened is what the evidence chain has.
	asked, happened []string

	kept    map[wire.Pseudonym]agents.Definition
	reviews []agents.Review
}

// newBench returns a bench with an area that lets its agents work under supervision at most.
func newBench(t *testing.T) *bench {
	t.Helper()
	made := &bench{t: t, kept: map[wire.Pseudonym]agents.Definition{}}
	made.admission = agents.Admission{
		Admitted: true, Ceiling: agents.Supervised, MaxRuntime: wire.Duration(2 * time.Hour),
	}
	made.Agents = agents.New(k03{made}, k04{made}, records{made}, agents.AreaRules{
		works: {Ceiling: agents.Supervised, Grace: 3 * day, Review: 90 * day},
	})
	return made
}

// terms are those of the agent of the tests.
func terms() agents.Terms {
	return agents.Terms{
		Name: "travel-costs", Owner: owner, Responsible: overseer, Area: works, Entry: entry,
		Ceiling: agents.Supervised, MaxRuntime: wire.Duration(time.Hour),
		Scopes: []string{"read:space/contracts", "write:target/mail"},
	}
}

// keep puts an agent at work into the book, changed as a test needs it.
func (b *bench) keep(changes ...func(*agents.Definition)) {
	now := time.Now()
	kept := agents.Definition{
		ID: agent, Terms: terms(), State: agents.Active, Revision: 3,
		Qualification: wire.At(now.Add(40 * day)), Oversight: wire.At(now.Add(50 * day)),
	}
	for _, change := range changes {
		change(&kept)
	}
	b.kept[agent] = kept
}

// as returns a person who asks in the area of the tests.
func as(person wire.Pseudonym) agents.Person { return agents.Person{ID: person, Area: works} }

// change lets somebody change the agent of the tests in its current revision.
func (b *bench) change(by wire.Pseudonym, wanted agents.Change) (agents.Definition, error) {
	basis := agents.Basis{Agent: agent, Revision: b.kept[agent].Revision}
	return b.Change(b.t.Context(), book{b}, as(by), basis, wanted)
}

// said returns the reason of a refusal, or the text of another error.
func said(err error) string {
	var refused *refusal.Refusal
	switch {
	case err == nil:
		return ""
	case errors.As(err, &refused):
		return string(refused.Reason)
	case refusal.IsDenial(err):
		return "denied"
	}
	return err.Error()
}

// k03 is K03 on a bench. It knows the patterns of two scopes.
type k03 struct{ *bench }

// Require implements agents.Access.
func (k k03) Require(_ context.Context, action agents.Action, area wire.Area) error {
	k.asked = append(k.asked, string(action)+" in "+string(area))
	switch {
	case k.silent:
		return errSilent
	case slices.Contains(k.entitled, action):
		return nil
	}
	return &refusal.Denial{}
}

// Scope implements agents.Access.
func (k k03) Scope(resource string) (bool, error) {
	return strings.HasPrefix(resource, "space/") || resource == "target/mail", nil
}

// k04 is K04 on a bench.
type k04 struct{ *bench }

// Of implements agents.Admissions.
func (k k04) Of(_ context.Context, about wire.ID, area wire.Area) (agents.Admission, error) {
	if k.silent {
		return agents.Admission{}, errSilent
	}
	if about != entry || area != works {
		return agents.Admission{}, nil
	}
	return k.admission, nil
}

// isActive reports whether somebody is active in the area.
func isActive(person wire.Pseudonym) bool {
	return person == owner || person == overseer || person == other
}

// records are the agents for reading.
type records struct{ *bench }

// Agent implements agents.Records.
func (r records) Agent(_ context.Context, id wire.Pseudonym) (*agents.Standing, error) {
	found, known := r.kept[id]
	if !known {
		return nil, nil
	}
	return &agents.Standing{
		Definition: found, OwnerActive: isActive(found.Owner), ResponsibleActive: isActive(found.Responsible),
		AsOf: time.Now(),
	}, nil
}

// Agents implements agents.Records. It answers with everything that the filter does not leave out because
// of its reader.
func (r records) Agents(_ context.Context, filter agents.Filter) ([]agents.Definition, error) {
	var found []agents.Definition
	for _, each := range r.kept {
		if filter.Reader == "" || each.State == agents.Active || filter.Reader == each.Owner {
			found = append(found, each)
		}
	}
	return found, nil
}

// Hidden implements agents.Records.
func (r records) Hidden(ctx context.Context, filter agents.Filter) (bool, error) {
	seen, err := r.Agents(ctx, filter)
	return len(seen) < len(r.kept), err
}

// book is what one change sees and keeps.
type book struct{ *bench }

// Agent implements agents.Book.
func (b book) Agent(_ context.Context, id wire.Pseudonym) (*agents.Definition, error) {
	found, known := b.kept[id]
	if !known {
		return nil, nil
	}
	return &found, nil
}

// Active implements agents.Book.
func (b book) Active(_ context.Context, person wire.Pseudonym, area wire.Area) (bool, error) {
	return isActive(person) && area == works, nil
}

// Save implements agents.Book.
func (b book) Save(
	_ context.Context, changed agents.Definition, happened ...agents.Event,
) (agents.Definition, []wire.EvidenceRef, error) {
	changed.Revision++
	proofs := make([]wire.EvidenceRef, len(happened))
	for index, event := range happened {
		b.happened = append(b.happened, strings.TrimSpace(string(event.Kind)+" "+event.Reason))
		proofs[index].Sequence = uint64(len(b.happened))
		changed.Evidence = proofs[index]
	}
	b.kept[changed.ID] = changed
	return changed, proofs, nil
}

// AddReview implements agents.Book.
func (b book) AddReview(_ context.Context, review agents.Review) error {
	b.reviews = append(b.reviews, review)
	return nil
}
