// Who may do what with halts: K03 decides. While it does not, whoever may halt something can still do
// it with a remembered role, because stopping must not depend on K03 (K14 LLD 3.2).

package orders

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// renewal is the age at which a remembered role is written down again if K03 still says the same.
const renewal = 24 * time.Hour

// Action is what a person does with halts, as K03 names it (k03.policy-schema.v1).
type Action string

// The actions about halts.
const (
	ToOrder   Action = "halt.order"
	ToRelease Action = "halt.release"
)

// Question asks whether a person may do something.
type Question struct {
	Action  Action
	Subject Subject
	// Second says that the person is the second one to agree.
	Second bool
}

// Verdict is what K03 has decided.
type Verdict struct {
	Allowed  bool
	Decision wire.ID
	// Evidence is the entry of K03 with the reason.
	Evidence wire.EvidenceRef
}

// Refused is returned when somebody may not do what they ask for.
type Refused struct {
	// Evidence is the entry that has the reason already, if there is one.
	Evidence *wire.EvidenceRef
	Cause    error
}

// Error implements error.
func (r *Refused) Error() string {
	return "not allowed: " + r.Cause.Error()
}

// Unwrap returns the reason.
func (r *Refused) Unwrap() error {
	return r.Cause
}

// denied is the answer to whom K03 has denied something.
func denied(verdict Verdict) error {
	return &Refused{&verdict.Evidence, errors.New("K03 denies it with the decision " + string(verdict.Decision))}
}

// personal returns an error unless a person is behind the call. Agents and service accounts do nothing
// with halts, also not for a person.
func personal(call callctx.Call) error {
	reason := ""
	switch token := call.Token; {
	case token == nil:
		reason = "nobody is behind the call"
	case !token.Subject.IsPerson():
		reason = "no person is behind the call"
	default:
		if _, acts := token.Agent(); acts {
			reason = "an agent acts for the person"
		}
	}
	if reason == "" {
		return nil
	}
	return &Refused{Cause: errors.New(reason)}
}

// causeOf returns who brings a change about.
func causeOf(call callctx.Call, authority halts.Authority, principal wire.Pseudonym) halts.Cause {
	return halts.Cause{
		Origin:    halts.Origin{Run: call.Run, Purpose: call.Purpose},
		Principal: principal, Authority: authority,
	}
}

// byRule lets K21 halt by its rules what a rule can be about (K21 LLD 3).
func byRule(_ context.Context, call callctx.Call, question Question) (halts.Cause, error) {
	if number, _, _ := strings.Cut(call.Caller, "-"); number != "k21" {
		return halts.Cause{}, personal(call)
	}
	byRules := []halts.Scope{halts.Agent, halts.Tool, halts.ActionType}
	if !slices.Contains(byRules, question.Subject.Scope) {
		return halts.Cause{}, &Refused{
			Cause: errors.New("no rule halts the scope " + string(question.Subject.Scope)),
		}
	}
	return causeOf(call, halts.ByRule, halts.Rule), nil
}

// mayOrder returns what allows a person to halt something: a decision of K03 or, if there is none, the
// role that K14 remembers from an earlier one.
func (s *Service) mayOrder(ctx context.Context, call callctx.Call, question Question) (halts.Cause, error) {
	if err := personal(call); err != nil {
		return halts.Cause{}, err
	}
	cause := causeOf(call, halts.ByDecision, call.Token.Subject)
	cause.Area = call.Token.Area
	verdict, missing := s.Authority.Decide(ctx, question)
	switch {
	case missing == nil && verdict.Allowed:
		cause.Decision = verdict.Decision
		return cause, nil
	case missing == nil:
		// What K03 denies now, a remembered role must not allow later.
		err := s.learn(ctx, call, verdict, []Subject{question.Subject}, []bool{false})
		if err == nil {
			err = denied(verdict)
		}
		return halts.Cause{}, err
	case refuses(missing):
		return halts.Cause{}, missing
	}
	err := s.Ledger.Read(ctx, func(book *halts.Book) {
		if role, known := roleFor(book, call.Token, question.Subject); known {
			cause.Authority, cause.Decision, missing = halts.ByRole, role.Decision, nil
		}
	})
	if err == nil {
		err = missing
	}
	return cause, err
}

// refuses reports whether an error of K03 is a refusal, and not a missing decision.
func refuses(err error) bool {
	var refused *Refused
	return errors.As(err, &refused)
}

// roleFor returns the remembered role with which a person may halt something. For the scope area it is
// only for the person's own one.
func roleFor(book *halts.Book, person *callctx.Token, subject Subject) (halts.Role, bool) {
	role, known := book.Role(person.Subject, person.Area, subject.Scope)
	return role, known && (subject.Scope != halts.Area || subject.Target == string(person.Area))
}

// learn remembers what K03 has said about subjects, by their scopes. What is known already is written
// down again only when it gets old.
func (s *Service) learn(
	ctx context.Context, call callctx.Call, verdict Verdict, subjects []Subject, allowed []bool,
) error {
	news := halts.Roles{Person: call.Token.Subject, Area: call.Token.Area, Decision: verdict.Decision}
	err := s.Ledger.Read(ctx, func(book *halts.Book) {
		for index, subject := range subjects {
			role, known := roleFor(book, call.Token, subject)
			switch {
			case known && !allowed[index]:
				news.Denied = append(news.Denied, subject.Scope)
			case allowed[index] && (!known || time.Since(role.Decided.Time) > renewal):
				news.Allowed = append(news.Allowed, subject.Scope)
			}
		}
	})
	if err != nil || len(news.Allowed)+len(news.Denied) == 0 {
		return err
	}
	_, err = s.propose(ctx, halts.Command{Roles: &news})
	return err
}
