// The world of these tests: everybody whom the executor asks, in one type. It notes the order of the
// questions, and each of them can fail.

package execution_test

import (
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	anna    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	clerk   wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
	mailbox                = "smtp:mailbox/self"
	runtime                = "the-key-of-the-runtime"
	toBen                  = `{"to": ["ben@example.org"], "subject": "Lunch", "body": "At noon?"}`
)

// noon is the time in these tests.
var noon = time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)

// down is an error of a component that does not answer.
var down = problem.Shared("k11").New("halted.provider")

// world answers for everybody.
type world struct {
	t        *testing.T
	executor *execution.Executor
	// asked are the questions in their order. The second time a question has the end " again".
	asked []string
	// failures are the errors of those who fail, by the name of the question.
	failures map[string]error
	// leave is called while the tool is at work.
	leave context.CancelFunc

	declared  declaration.Declaration
	pass      execution.Pass
	admission installation.Admission
	book      *rulebook.Book
	said      execution.Outcome
	// used says that K19 has seen the use of the token.
	used      bool
	known     *execution.Execution
	abandoned []execution.Execution
	// stopped is what a guardian has said. K11 hears it at its second look.
	stopped *execution.Block

	// planned is what the adapter was asked about, and sent what it got.
	planned, sent execution.Shipment
	begun         []execution.Execution
	settled       []execution.Execution
	recanted      []declaration.Declaration
}

// newWorld returns a world in which a mail to Ben is allowed and everybody says yes.
func newWorld(t *testing.T) *world {
	t.Helper()
	connected, err := installation.New([]string{"example.org"},
		[]installation.Tool{{
			ID: "mail-gateway", Adapter: "k11-adapter-smtp", LearnsPerson: true,
			Guardian: &installation.Guardian{Name: "k20-smtp", Endpoint: "smtp://k20-smtp:465"},
		}},
		[]installation.Target{{
			Name: mailbox, Tool: "mail-gateway", Kind: "mailbox", DataClass: "internal", Resource: "agents@example.org",
		}})
	if err != nil {
		t.Fatal(err)
	}
	made := &world{
		t: t, failures: map[string]error{}, book: book(t), said: execution.Outcome{State: execution.Done},
		declared: allowed(t),
		admission: installation.Admission{
			Admitted: true, ActionTypes: []string{"mail.send"}, Autonomy: installation.Supervised,
			Manifest: installation.Manifest{
				Endpoint: "smtp://mail.example.org:465", Class: "C", Guarded: true, ActionTypes: []string{"mail.send"},
				Outcome: installation.Outcome{Guarantee: installation.Unverifiable},
			},
		},
	}
	made.pass = execution.Pass{
		ID: made.declared.Token.ID, Declaration: made.declared.ID, Subject: anna, Acting: clerk, Key: runtime,
		Action: made.declared.Action, Tool: made.declared.Tool, Target: mailbox, Params: made.declared.Params,
		Expires: made.declared.Token.Expires,
	}
	made.executor = &execution.Executor{
		Installation: connected, Types: actiontype.Product(), Detector: detect.New(connected.Domains),
		Tools: made, Books: made, Halts: made, Tokens: made, Receipts: made, Adapters: made, Decisions: made,
		Limits: made, Records: made, Proofs: made, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return noon }, Hearing: 300 * time.Millisecond,
	}
	return made
}

// book returns rules of the product with these expressions as prohibitions.
func book(t *testing.T, forbidden ...string) *rulebook.Book {
	t.Helper()
	var rules []*rulebook.Rule
	for _, each := range forbidden {
		rule, err := rulebook.Compile(rulebook.Content{
			ID: "baseline.mail.never", Tier: rulebook.TierBaseline, Type: rulebook.Prohibition, Title: "Never",
			ReasonCode: "never", Owner: "product", ActionTypes: []string{"mail.send"},
			Rego: "package rule\n\ndeny if " + each + "\n",
		}, 1)
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, rule)
	}
	made, err := rulebook.NewBook(rules)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// token returns the step token of the agent.
func token() *callctx.Token {
	return &callctx.Token{
		ID: "0194b0a0-0000-7000-8000-000000000001", Subject: anna, Actor: &callctx.Actor{Subject: clerk},
		Area: "finance", Autonomy: "supervised", Expires: noon.Add(3 * time.Minute).Unix(),
		Confirmation: callctx.Confirmation{Thumbprint: runtime},
		Step: &callctx.Step{
			Plan: "0194b0a0-0000-7000-8000-000000000003", Number: 3, Attempt: 1, Target: mailbox,
		},
	}
}

// allowed returns the declaration of a mail to Ben with its action token.
func allowed(t *testing.T) declaration.Declaration {
	t.Helper()
	kind, _ := actiontype.Product().Type("mail.send")
	normal, err := kind.Normalise([]byte(toBen), mailbox)
	if err != nil {
		t.Fatal(err)
	}
	behind := token()
	return declaration.Declaration{
		ID: wire.NewID(), Attempt: declaration.Attempt{Plan: behind.Step.Plan, Step: 3, Number: 1},
		StepToken: behind.ID, StepEnds: time.Unix(behind.Expires, 0), Run: "0194b0a0-0000-7000-8000-000000000004",
		Area: "finance", Purpose: "office.mail", Principal: anna, Acting: clerk,
		Action: "mail.send", Tool: "mail-gateway@1.4.0", Target: mailbox, Params: normal.Hash(),
		State: declaration.Allowed, Reservation: wire.NewID(),
		Token: declaration.Token{ID: wire.NewID(), Expires: noon.Add(2 * time.Minute)},
	}
}

// order returns the request to send the mail.
func (w *world) order() execution.Order {
	return execution.Order{
		Call: callctx.Call{
			Caller: "k06-proxy", Purpose: w.declared.Purpose, Run: w.declared.Run, Token: token(),
		},
		Key: "one", Content: wire.SHA256([]byte("one")), Declaration: w.declared.ID,
		Parameters: []byte(toBen), Token: "signed",
	}
}

// execute asks for an execution.
func (w *world) execute(order execution.Order) (execution.Execution, error) {
	w.t.Helper()
	ctx, cancel := callctx.With(w.t.Context(), order.Call)
	defer cancel()
	w.leave = cancel
	return w.executor.Execute(ctx, order)
}

// ask notes a question and returns the error with which it fails.
func (w *world) ask(name string) error {
	if w.wasAsked(name) {
		name += " again"
	}
	w.asked = append(w.asked, name)
	return w.failures[name]
}

// wasAsked reports whether somebody was asked something.
func (w *world) wasAsked(name string) bool { return slices.Contains(w.asked, name) }

// alone complains when K11 does something for its caller that it has to do whether or not there still is one.
func (w *world) alone(ctx context.Context) {
	if call, _ := callctx.From(ctx); ctx.Err() != nil || call.Token != nil || call.Run != w.declared.Run {
		w.t.Errorf("not done on K11's own account in the run: %v, %+v", ctx.Err(), call)
	}
}

func (w *world) Admission(context.Context, string, string, wire.Area) (installation.Admission, error) {
	return w.admission, w.ask("admission")
}

func (w *world) InForce(context.Context, wire.Area) (*rulebook.Book, error) {
	return w.book, w.ask("rules")
}

func (w *world) CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem {
	wanted := []halt.Use{
		{Scope: halt.ActionType, Target: "mail.send"}, {Scope: halt.Tool, Target: "mail-gateway"},
		{Scope: halt.Token, Target: string(w.declared.Token.ID)},
	}
	if call.Token == nil || !slices.Equal(uses, wanted) {
		w.t.Errorf("asked for halts of %+v and %+v", call, uses)
	}
	halted, _ := problem.As(w.ask("halts"))
	return halted
}

func (w *world) Read(context.Context, string) (execution.Pass, error) { return w.pass, w.ask("read") }

func (w *world) Consume(ctx context.Context, used wire.ID, params wire.Hash) error {
	w.alone(ctx)
	if used != w.declared.Token.ID || params != w.declared.Params {
		w.t.Errorf("token %s is used for %s", used, params)
	}
	return w.ask("consume")
}

func (w *world) Spent(_ context.Context, ended wire.ID) (bool, error) {
	if ended != w.declared.Token.ID {
		w.t.Errorf("token %s ends", ended)
	}
	return w.used, w.ask("spent")
}

func (w *world) Sign(_ context.Context, about execution.Execution) (execution.Receipt, error) {
	if about.ID == "" || about.Sent == "" || about.Rulebook == "" || !about.Started.Equal(noon) {
		w.t.Errorf("a receipt about %+v", about)
	}
	signed := jose.SignatureSet{Payload: "receipt"}
	return execution.Receipt{Signed: signed, Hash: wire.SHA256([]byte("receipt"))}, w.ask("receipt")
}

func (w *world) Check(_ context.Context, planned execution.Shipment) error {
	if planned.Token != "" || planned.Receipt != nil {
		w.t.Errorf("the token of %s leaves before it is used", planned.Action)
	}
	w.planned = planned
	return w.ask("check")
}

func (w *world) Perform(ctx context.Context, sent execution.Shipment) (execution.Outcome, error) {
	w.leave()
	w.alone(ctx)
	w.sent = sent
	return w.said, w.ask("perform")
}

func (w *world) Decided(
	_ context.Context, denied declaration.Declaration,
) (wire.EvidenceRef, wire.EvidenceRef, error) {
	return wire.EvidenceRef{Sequence: 1}, wire.EvidenceRef{Sequence: 2}, w.ask("decided " + string(denied.State))
}

func (w *world) Release(context.Context, wire.ID) { _ = w.ask("release") }

func (w *world) Declaration(context.Context, wire.ID) (declaration.Declaration, error) {
	return w.declared, w.ask("declaration")
}

func (w *world) Execution(context.Context, wire.ID) (execution.Execution, error) {
	err := w.ask("execution")
	if w.known == nil {
		return execution.Execution{}, declaration.ErrUnknown
	}
	return *w.known, err
}

func (w *world) Parameters(context.Context, wire.ID) (jsontext.Value, error) {
	return []byte(toBen), w.ask("parameters")
}

func (w *world) Known(context.Context, string, string) (execution.Execution, bool, error) {
	err := w.ask("known")
	if w.known == nil {
		return execution.Execution{}, false, err
	}
	return *w.known, true, err
}

func (w *world) Begin(_ context.Context, begun execution.Execution) error {
	w.begun = append(w.begun, begun)
	return w.ask("begin")
}

func (w *world) Recant(_ context.Context, denied declaration.Declaration) error {
	w.recanted = append(w.recanted, denied)
	return w.ask("recant")
}

func (w *world) Abandoned(context.Context, time.Time) ([]execution.Execution, error) {
	return w.abandoned, w.ask("abandoned")
}

func (w *world) Settled(context.Context, wire.ID) (wire.EvidenceRef, wire.EvidenceRef, error) {
	if err := w.ask("proven"); err != nil {
		return wire.EvidenceRef{}, wire.EvidenceRef{}, err
	}
	return wire.EvidenceRef{Sequence: 3}, wire.EvidenceRef{Sequence: 4}, nil
}
