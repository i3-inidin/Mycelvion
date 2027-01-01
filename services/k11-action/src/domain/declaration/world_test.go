// The world of these tests: everybody whom the desk asks, in one type. It notes the order of the
// questions, and each of them can fail.

package declaration_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	anna     wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	clerk    wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
	mailbox                 = "smtp:mailbox/self"
	invoices                = "smtp:mailbox/invoices"
	toBen                   = `{"to": ["ben@example.org"], "subject": "Lunch", "body": "At noon?"}`
	ticket                  = `{"system": "helpdesk", "title": "VPN", "description": "It does not connect."}`
)

// catalogues are those of K03 in these tests.
const catalogues = `{"version": "1",
  "purposes": [{"id": "office.mail", "data_classes": ["public", "internal", "confidential"], "agents_allowed": true}],
  "data_classes": [{"id": "public", "rank": 0}, {"id": "internal", "rank": 1}, {"id": "confidential", "rank": 2}],
  "label_mapping": {"default_without_label": "internal"}}`

// The entries of K03 and K16 about their answers, and that of K03 when K19 has asked it.
var (
	saidByK03 = wire.EvidenceRef{Sequence: 7}
	saidByK16 = wire.EvidenceRef{Sequence: 8}
	saidToK19 = wire.EvidenceRef{Sequence: 9}
)

// world answers for everybody.
type world struct {
	t     *testing.T
	desk  *declaration.Desk
	asked []string
	// failures are the errors of those who fail, by the name of the question.
	failures map[string]error
	// leave ends the time of the caller right after the question with the name last.
	leave context.CancelFunc
	last  string

	admission installation.Admission
	allowed   bool
	fits      bool
	book      *rulebook.Book
	past      []rulebook.Past
	referrals []referral.Referral

	question decision.Question
	needs    declaration.Needs
	planned  declaration.Planned
	ends     time.Time
	stored   time.Time
	order    declaration.Order
	proven   []declaration.Declaration
	ended    []declaration.Declaration
	opened   []*referral.Referral
	known    *declaration.Declaration
	// used says that the action token was used before.
	used bool
}

// newWorld returns a world in which everybody says yes to a mail.
func newWorld(t *testing.T, rules ...*rulebook.Rule) *world {
	t.Helper()
	shipped, err := rulebook.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	book, err := rulebook.NewBook(append(shipped, rules...))
	if err != nil {
		t.Fatal(err)
	}
	connected := connect(t, true)
	made := &world{
		t: t, failures: map[string]error{}, allowed: true, fits: true, book: book,
		admission: installation.Admission{
			Admitted: true, ActionTypes: []string{"mail.send"}, Autonomy: installation.Supervised,
			Manifest: installation.Manifest{Class: "B", ActionTypes: []string{"mail.send", "calendar.write"}},
		},
	}
	made.desk = &declaration.Desk{
		Installation: connected, Types: actiontype.Product(), Detector: detect.New(connected.Domains),
		Tools: made, Catalogues: made, Rights: made, Limits: made, Books: made, Adapters: made, Tokens: made,
		Proofs: made, Records: made, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return noon },
	}
	return made
}

// connect returns an installation with two mailboxes and an adapter that learns whose a mail is, or does not.
func connect(t *testing.T, learns bool) *installation.Installation {
	t.Helper()
	connected, err := installation.New([]string{"example.org"},
		[]installation.Tool{{ID: "mail-gateway", Adapter: "k11-adapter-smtp", LearnsPerson: learns}},
		[]installation.Target{
			{Name: mailbox, Tool: "mail-gateway", Kind: "mailbox", DataClass: "internal"},
			{Name: invoices, Tool: "mail-gateway", Kind: "mailbox", Area: "finance", DataClass: "secret"},
		})
	if err != nil {
		t.Fatal(err)
	}
	return connected
}

// token returns the step token of the agent for the first attempt of step 3.
func token() *callctx.Token {
	return &callctx.Token{
		ID: "0194b0a0-0000-7000-8000-000000000001", Subject: anna, Actor: &callctx.Actor{Subject: clerk},
		Area: "finance", Autonomy: "supervised", Delegation: "0194b0a0-0000-7000-8000-000000000002",
		Expires: noon.Add(3 * time.Minute).Unix(),
		Step: &callctx.Step{
			Plan: "0194b0a0-0000-7000-8000-000000000003", Number: 3, Attempt: 1, Target: mailbox,
		},
	}
}

// mail returns the wish of the agent to write to Ben.
func mail() declaration.Wish {
	behind := token()
	return declaration.Wish{
		Call: callctx.Call{
			Caller: "k06-proxy", Purpose: "office.mail", Run: "0194b0a0-0000-7000-8000-000000000004", Token: behind,
		},
		Key: "one", Content: wire.SHA256([]byte("one")), Plan: behind.Step.Plan, Step: behind.Step.Number,
		Action: "mail.send", Tool: "mail-gateway@1.4.0", Target: mailbox, Parameters: []byte(toBen),
		DataClass: "public",
	}
}

// declare lets the agent declare.
func (w *world) declare(wish declaration.Wish) (declaration.Declaration, error) {
	w.t.Helper()
	ctx, cancel := callctx.With(w.t.Context(), wish.Call)
	defer cancel()
	return w.desk.Declare(ctx, wish)
}

// ask notes a question and returns the error with which it fails.
func (w *world) ask(name string) error {
	w.asked = append(w.asked, name)
	if name == w.last {
		w.leave()
	}
	return w.failures[name]
}

// wasAsked reports whether somebody was asked something.
func (w *world) wasAsked(name string) bool { return slices.Contains(w.asked, name) }

func (w *world) Admission(_ context.Context, _, _ string, _ wire.Area) (installation.Admission, error) {
	return w.admission, w.ask("admission")
}

func (w *world) Catalogue() (*catalogue.Catalogue, error) {
	if err := w.ask("catalogue"); err != nil {
		return nil, err
	}
	return catalogue.Read([]byte(catalogues))
}

func (w *world) Decide(_ context.Context, question decision.Question) (decision.Decision, error) {
	w.question = question
	result := "deny"
	if w.allowed {
		result = "allow"
	}
	decided := decision.Decision{
		ID: wire.NewID(), Result: result, PolicyVersion: "7", Rules: []string{"baseline-1"}, Evidence: saidByK03,
	}
	return decided, w.ask("k03")
}

func (w *world) Reserve(_ context.Context, needs declaration.Needs) (declaration.Room, error) {
	w.needs = needs
	if err := w.ask("k16"); err != nil {
		return declaration.Room{}, err
	}
	if !w.fits {
		return declaration.Room{Short: []string{"mail.per-agent-day"}, Evidence: saidByK16}, nil
	}
	return declaration.Room{Reservation: wire.NewID(), Evidence: saidByK16}, nil
}

func (w *world) Release(ctx context.Context, _ wire.ID) {
	if ctx.Err() != nil {
		w.t.Error("the reservation is released in a context that has ended")
	}
	_ = w.ask("release")
}

func (w *world) InForce(context.Context, wire.Area) (*rulebook.Book, error) {
	return w.book, w.ask("rules")
}

func (w *world) Check(ctx context.Context, planned declaration.Planned) error {
	w.planned = planned
	w.ends, _ = ctx.Deadline()
	return w.ask("adapter")
}

func (w *world) Issue(_ context.Context, order declaration.Order) (declaration.Token, error) {
	w.order = order
	if err := w.ask("k19"); err != nil {
		return declaration.Token{}, err
	}
	return declaration.Token{ID: wire.NewID(), Text: "signed", Expires: noon.Add(2 * time.Minute)}, nil
}

func (w *world) Revoke(ctx context.Context, _ wire.ID) (bool, error) {
	if ctx.Err() != nil {
		w.t.Error("the token is revoked in a context that has ended")
	}
	return w.used, w.ask("revoke")
}

func (w *world) Declared(context.Context, declaration.Declaration) error { return w.ask("declared") }

func (w *world) Decided(
	_ context.Context, decided declaration.Declaration,
) (wire.EvidenceRef, wire.EvidenceRef, error) {
	if err := w.ask("decided"); err != nil {
		return wire.EvidenceRef{}, wire.EvidenceRef{}, err
	}
	w.proven = append(w.proven, decided)
	return wire.EvidenceRef{Sequence: 1}, wire.EvidenceRef{Sequence: 2}, nil
}

func (w *world) Begin(_ context.Context, wish declaration.Declaration) (declaration.Declaration, error) {
	if err := w.ask("begin"); err != nil {
		return declaration.Declaration{}, err
	}
	if w.known != nil {
		return *w.known, nil
	}
	return wish, nil
}

func (w *world) Stop(ctx context.Context, _ declaration.Declaration) error {
	if call, _ := callctx.From(ctx); ctx.Err() != nil || call.Token != nil {
		w.t.Error("a declaration is let go in the context of its caller")
	}
	return w.ask("stop")
}

func (w *world) End(ctx context.Context, decided declaration.Declaration, opened *referral.Referral) error {
	if call, _ := callctx.From(ctx); ctx.Err() != nil || call.Token != nil {
		w.t.Error("a decision is stored in the context of its caller")
	}
	w.stored, _ = ctx.Deadline()
	if err := w.ask("end"); err != nil {
		return err
	}
	w.ended, w.opened = append(w.ended, decided), append(w.opened, opened)
	return nil
}

func (w *world) Withdraw(context.Context, declaration.Declaration) error { return w.ask("withdraw") }

func (w *world) Declaration(context.Context, wire.ID) (declaration.Declaration, error) {
	return *w.known, w.ask("declaration")
}

func (w *world) Earlier(context.Context, declaration.Declaration) ([]rulebook.Past, error) {
	return w.past, w.ask("earlier")
}

func (w *world) Referrals(context.Context, referral.Bound) ([]referral.Referral, error) {
	return w.referrals, w.ask("referrals")
}
