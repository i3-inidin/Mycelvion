package orders

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The people that the tests use, and an agent.
var (
	anna  = wire.Pseudonym("p-" + strings.Repeat("a", 26))
	bert  = wire.Pseudonym("p-" + strings.Repeat("b", 26))
	cleo  = wire.Pseudonym("p-" + strings.Repeat("c", 26))
	agent = wire.Pseudonym("a-" + strings.Repeat("d", 26))
)

// errAway is what a component that does not answer looks like.
var errAway = errors.New("no answer")

// fixture is the service with stand-ins for everything it needs.
type fixture struct {
	*testing.T
	*Service
	ledger *ledger
	rules  *rules
	signer *signer
}

// newFixture returns the service of a new cluster. K03 allows everything to everybody.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{T: t, ledger: &ledger{}, rules: &rules{}, signer: &signer{}}
	f.ledger.apply(halts.Command{Found: &halts.Found{ID: wire.NewID(), Origin: halts.Origin{Run: wire.NewID()}}})
	f.allow(func(wire.Pseudonym, Question) bool { return true })
	f.Service = &Service{
		Ledger: f.ledger, Authority: f.rules, Signer: f.signer,
		Installation: "test", Minutes: 15, InstallationMinutes: 60,
	}
	return f
}

// ledger is a cluster with one book.
type ledger struct {
	book halts.Book
	// taught are the roles that were written down.
	taught []halts.Roles
	// alone says that there is no majority.
	alone bool
}

func (l *ledger) Read(_ context.Context, read func(*halts.Book)) error {
	if l.alone {
		return halts.ErrNoMajority
	}
	read(&l.book)
	return nil
}

func (l *ledger) Propose(_ context.Context, command halts.Command) (halts.Outcome, error) {
	if l.alone {
		return halts.Outcome{}, halts.ErrNoMajority
	}
	return l.apply(command), nil
}

func (l *ledger) apply(command halts.Command) halts.Outcome {
	command.At, command.Form = wire.Now(), halts.Form
	if command.Roles != nil {
		l.taught = append(l.taught, *command.Roles)
	}
	return l.book.Apply(command)
}

// last returns the newest entry for the evidence chain.
func (l *ledger) last() halts.Entry {
	return l.book.Journal[len(l.book.Journal)-1]
}

// rules is K03.
type rules struct {
	allows func(person wire.Pseudonym, question Question) bool
	fault  error
	asked  []Question
	// last is the newest decision.
	last wire.ID
}

// allow sets what K03 allows from now on.
func (f *fixture) allow(allows func(person wire.Pseudonym, question Question) bool) {
	f.rules.allows = allows
}

func (r *rules) Decide(ctx context.Context, question Question) (Verdict, error) {
	if r.fault != nil {
		return Verdict{}, r.fault
	}
	call, _ := callctx.From(ctx)
	r.asked, r.last = append(r.asked, question), wire.NewID()
	return Verdict{
		Allowed: r.allows(call.Token.Subject, question), Decision: r.last,
		Evidence: wire.EvidenceRef{Sequence: uint64(len(r.asked))},
	}, nil
}

func (r *rules) DecideAll(ctx context.Context, action Action, subjects []Subject) ([]bool, Verdict, error) {
	allowed := make([]bool, len(subjects))
	var verdict Verdict
	for index, subject := range subjects {
		one, err := r.Decide(ctx, Question{action, subject, false})
		if err != nil {
			return nil, Verdict{}, err
		}
		allowed[index], verdict = one.Allowed, Verdict{Decision: one.Decision, Evidence: one.Evidence}
	}
	return allowed, verdict, nil
}

// signer is K18.
type signer struct {
	fault error
	// signed is the last statement.
	signed []byte
}

func (s *signer) Sign(_ context.Context, statement []byte) (jsontext.Value, error) {
	if s.fault != nil {
		return nil, s.fault
	}
	s.signed = statement
	return jsontext.Value(`{"signatures":[]}`), nil
}

// call returns the call of a person through K01 with its context.
func (f *fixture) call(person wire.Pseudonym) (context.Context, callctx.Call) {
	f.Helper()
	call := callctx.NewCall("operations")
	call.Caller, call.Token = "k01", &callctx.Token{Subject: person, Area: "sales"}
	return f.with(call)
}

// with returns the context of a call.
func (f *fixture) with(call callctx.Call) (context.Context, callctx.Call) {
	f.Helper()
	ctx, cancel := callctx.With(f.Context(), call)
	f.Cleanup(cancel)
	return ctx, call
}

// wish returns the order to halt something, with a key of its own.
func wish(scope halts.Scope, target string) Wish {
	return Wish{
		Key: string(wire.NewID()), Scope: scope, Target: target, Effect: halts.Stop,
		Reason: halts.Reason{Code: "incident", Text: "it sends offers twice"},
	}
}

// halted orders a halt as a person, which must succeed.
func (f *fixture) halted(person wire.Pseudonym, scope halts.Scope, target string) halts.Halt {
	f.Helper()
	ctx, call := f.call(person)
	halt, err := f.Order(ctx, call, wish(scope, target))
	if err != nil {
		f.Fatal(err)
	}
	return halt
}

// refused checks that somebody may not do something, and whether K03 has the reason already.
func (f *fixture) refused(what string, err error, byK03 bool) {
	f.Helper()
	var refused *Refused
	if !errors.As(err, &refused) || (refused.Evidence != nil) != byK03 {
		f.Errorf("%s: %v", what, err)
	}
}

// fails checks that something ends with an error.
func (f *fixture) fails(what string, err, want error) {
	f.Helper()
	if !errors.Is(err, want) {
		f.Errorf("%s: %v, want %v", what, err, want)
	}
}
