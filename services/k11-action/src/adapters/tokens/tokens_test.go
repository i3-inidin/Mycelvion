package tokens_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// stage is K19 with K11 before it, for one attempt of a plan step.
type stage struct {
	t      *testing.T
	kernel *trusttest.Kernel
	k19    *neighbourstest.Tokens
	tokens *tokens.Tokens
	token  callctx.Token
}

// open starts K19 for an attempt.
func open(t *testing.T, attempt int) *stage {
	t.Helper()
	made := &stage{t: t, kernel: trusttest.New(t), token: neighbourstest.StepToken(attempt)}
	made.k19 = neighbourstest.NewTokens(t, made.kernel)
	catalogue := servicetest.Catalogue(t, "k11")
	signing := keys.NewService(made.kernel.Client("k11", keys.Provider(made.kernel.Vault.Address), nil), catalogue)
	calls := made.kernel.Client("k11", tokens.Provider(made.k19.Address), made.kernel.Issuer.Session(made.token))
	made.tokens = tokens.New(calls, signing, catalogue)
	return made
}

// order returns an allowed mail in one of the rounds in which it is decided.
func (s *stage) order(round int) declaration.Order {
	s.t.Helper()
	token := s.token
	return declaration.Order{
		Call: callctx.Call{Caller: "k06-proxy", Purpose: neighbourstest.Purpose, Token: &token},
		Mode: "write", Lifetime: 2 * time.Minute,
		Question: decision.Question{
			Action: "mail.send", DataClass: "internal",
			Resource: decision.Resource{Type: "Target", ID: neighbourstest.Mailbox},
		},
		Access: decision.Decision{ID: wire.NewID(), Result: "allow", PolicyVersion: "4.2"},
		Declaration: declaration.Declaration{
			ID: wire.NewID(), Round: round, Principal: token.Subject, Acting: token.Acting(),
			Delegation: token.Delegation, Area: token.Area, Purpose: neighbourstest.Purpose,
			Action: "mail.send", Tool: "mail-gateway@1.4.0", Target: neighbourstest.Mailbox,
			Params: wire.SHA256([]byte("a mail")), Reservation: wire.NewID(),
			Decision: declaration.Decision{Result: rulebook.Allow, Rulebook: "0123456789abcdef"},
		},
	}
}

// issue asks for a token.
func (s *stage) issue(order declaration.Order) (declaration.Token, error) {
	s.t.Helper()
	return s.tokens.Issue(neighbourstest.Within(s.t, s.token), order)
}

// briefly returns the context of a call that ends after a second.
func (s *stage) briefly() context.Context {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(neighbourstest.Within(s.t, s.token), time.Second)
	s.t.Cleanup(cancel)
	return ctx
}

// codeOf returns the code of a failure.
func codeOf(t *testing.T, err error) string {
	t.Helper()
	failure, known := problem.As(err)
	if !known {
		t.Fatalf("not a problem: %v", err)
	}
	return failure.Code
}

func TestIssue(t *testing.T) {
	s := open(t, 1)
	order := s.order(1)
	order.Declaration.Decision.Rules = []string{"default.payment.second-person@1"}
	order.Declaration.Decision.Referral = wire.NewID()
	issued, err := s.issue(order)
	if err != nil {
		t.Fatal(err)
	}
	if issued.Text == "" || time.Until(issued.Expires) < time.Minute {
		t.Errorf("the token %q ends at %s", issued.Text, issued.Expires)
	}
	taken, declared := s.k19.Orders()[0], order.Declaration
	if issued.ID != taken.Token || taken.Runtime != neighbourstest.Runtime || taken.RetryOf != nil {
		t.Errorf("token %s, order %+v", issued.ID, taken)
	}
	wanted := neighbourstest.Decided{
		Declaration: declared.ID, Subject: neighbourstest.Anna, Acting: neighbourstest.Clerk,
		Area: neighbourstest.Area, Purpose: neighbourstest.Purpose, Step: *s.token.Step,
		Action: "mail.send", Tool: "mail-gateway@1.4.0", Target: neighbourstest.Mailbox, Mode: "write",
		Parameters: declared.Params, Lifetime: 120, Access: order.Access.ID, Reservation: declared.Reservation,
		Approval: declared.Decision.Referral, Policy: "4.2", Rulebook: declared.Decision.Rulebook,
		Rules: []string{"default.payment.second-person@1"},
	}
	if !reflect.DeepEqual(taken.Decided, wanted) {
		t.Errorf("the decision says %+v instead of %+v", taken.Decided, wanted)
	}
}

func TestASecondAttemptCitesTheFirst(t *testing.T) {
	s := open(t, 2)
	order := s.order(1)
	order.Declaration.RetryOf = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)}
	if _, err := s.issue(order); err != nil {
		t.Fatal(err)
	}
	if cited := s.k19.Orders()[0].RetryOf; cited == nil || *cited != order.Declaration.RetryOf {
		t.Errorf("cited %v", cited)
	}
}

func TestWhatARefusalMeans(t *testing.T) {
	s := open(t, 1)
	for reason, wanted := range map[string]error{
		"forbidden.denied": declaration.ErrDenied, "forbidden.too_late": declaration.ErrStepUsed,
		"conflict.step_taken": declaration.ErrStepUsed, "conflict.outcome_unresolved": declaration.ErrBusy,
	} {
		s.k19.Fail("issue", reason)
		if token, err := s.issue(s.order(1)); !errors.Is(err, wanted) || token.Text != "" {
			t.Errorf("%s: %v", reason, err)
		}
	}
	// These say that K11 is wrong, or that K19 cannot answer. The agent is not denied anything.
	for reason, wanted := range map[string]string{
		"forbidden.decision": "k11.internal.unexpected", "forbidden.reservation": "k11.internal.unexpected",
		"invalid.request": "k11.internal.unexpected", "halted.halt": "k11.halted.provider",
		"halted.keys": "k11.halted.provider", "internal.unexpected": "k11.halted.provider",
	} {
		s.k19.Fail("issue", reason)
		_, err := s.issue(s.order(1))
		if code := codeOf(t, err); code != wanted {
			t.Errorf("%s: %s instead of %s", reason, code, wanted)
		}
		if failure, _ := problem.As(err); failure.First().Code != "k19."+reason {
			t.Errorf("%s comes from %s", reason, failure.First().Code)
		}
	}
}

func TestADenialNamesTheEntryOfK03(t *testing.T) {
	s := open(t, 1)
	s.k19.Fail("issue", "forbidden.denied")
	_, err := s.issue(s.order(1))
	refused, named := errors.AsType[*declaration.DeniedError](err)
	if wanted := (wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}); !named || refused.Access != wanted {
		t.Errorf("%v", err)
	}
	if code := codeOf(t, err); code != "k11.forbidden.denied" {
		t.Errorf("the cause is %s", code)
	}
}

func TestATokenWhoseAnswerGotLostIsNotGivenTwice(t *testing.T) {
	s := open(t, 1)
	s.k19.Delay("issue", time.Minute)
	ctx, leave := context.WithCancel(neighbourstest.Within(t, s.token))
	ended := make(chan error, 1)
	go func() {
		_, err := s.tokens.Issue(ctx, s.order(1))
		ended <- err
	}()
	for end := time.Now().Add(20 * time.Second); len(s.k19.Orders()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("K19 has not been asked")
		}
	}
	leave()
	if err := <-ended; codeOf(t, err) != "k11.halted.provider" {
		t.Errorf("without an answer: %v", err)
	}
	s.k19.Delay("issue", 0)
	if _, err := s.issue(s.order(2)); !errors.Is(err, declaration.ErrStepUsed) {
		t.Errorf("a second token for the attempt: %v", err)
	}
}

func TestOnlyADecisionThatAllowsIsSigned(t *testing.T) {
	s := open(t, 1)
	denied, unnamed, long := s.order(1), s.order(1), s.order(1)
	denied.Declaration.Decision.Result = rulebook.Deny
	unnamed.Declaration.Reservation = ""
	long.Lifetime = time.Hour
	stepless := s.order(1)
	stepless.Call.Token.Step = nil
	for name, order := range map[string]declaration.Order{
		"a denial": denied, "one without a reservation": unnamed, "a life of an hour": long, "no step": stepless,
	} {
		if _, err := s.issue(order); err == nil {
			t.Errorf("%s gets a token", name)
		}
	}
	if signed, asked := s.kernel.Vault.Used("sign "+tokens.Purpose), s.k19.Asked("issue"); signed != 0 || asked != 0 {
		t.Errorf("signed %d times, K19 asked %d times", signed, asked)
	}
}

func TestWithoutKeysNobodyIsAsked(t *testing.T) {
	s := open(t, 1)
	s.kernel.Vault.Fail("halted.provider")
	if _, err := s.issue(s.order(1)); codeOf(t, err) != "k11.halted.keys" {
		t.Errorf("%v", err)
	}
	if s.k19.Asked("issue") != 0 {
		t.Error("K19 was asked")
	}
}

func TestRevoke(t *testing.T) {
	s := open(t, 1)
	issued, err := s.issue(s.order(1))
	if err != nil {
		t.Fatal(err)
	}
	ctx := neighbourstest.Within(t, s.token)
	s.k19.Fail("revoke", "halted.provider")
	if _, err := s.tokens.Revoke(ctx, issued.ID); codeOf(t, err) != "k11.halted.provider" {
		t.Errorf("%v", err)
	}
	s.k19.Fail("revoke", "")
	for range 2 {
		if used, err := s.tokens.Revoke(ctx, issued.ID); used || err != nil {
			t.Errorf("an unused token: %t, %v", used, err)
		}
	}
	if state := s.k19.Orders()[0].State; state != "invalid" {
		t.Errorf("the token is %s", state)
	}
	if used, err := s.tokens.Revoke(ctx, wire.NewID()); used || err != nil {
		t.Errorf("a token nobody knows: %t, %v", used, err)
	}
	s.k19.Use(issued.ID)
	if used, err := s.tokens.Revoke(ctx, issued.ID); !used || err != nil {
		t.Errorf("a used token: %t, %v", used, err)
	}
}
