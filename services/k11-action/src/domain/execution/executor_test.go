package execution_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// before are the questions before the action token is used up, in their order.
var before = []string{
	"known", "declaration", "read", "admission", "rules", "halts", "check", "receipt", "begin",
}

func TestAnActionIsCarriedOutInTheFixedOrder(t *testing.T) {
	w := newWorld(t)
	made, err := w.execute(w.order())
	if err != nil {
		t.Fatal(err)
	}
	wanted := append(slices.Clone(before), "consume", "halts again", "perform", "settle", "proven")
	if !slices.Equal(w.asked, wanted) {
		t.Errorf("asked %q instead of %q", w.asked, wanted)
	}
	if made.State != execution.Done || made.Evidence.Sequence != 3 || made.StepEvidence.Sequence != 4 {
		t.Errorf("the outcome is %+v", made)
	}
	begun := w.begun[0]
	if begun.State != execution.Sending || !begun.Until.After(noon) || begun.Declared.ID != w.declared.ID {
		t.Errorf("begun with %+v", begun)
	}
	if string(begun.Parameters) == "" || w.settled[0].Parameters != nil {
		t.Error("the parameters are kept only until the outcome is known")
	}
}

func TestTheAdapterGetsWhatWasDeclared(t *testing.T) {
	w := newWorld(t)
	made, err := w.execute(w.order())
	if err != nil {
		t.Fatal(err)
	}
	sent := w.sent
	if sent.Execution != made.ID || sent.Action != "mail.send" || sent.Mode != "write" || sent.Target != mailbox ||
		sent.Resource != "agents@example.org" || wire.SHA256(sent.Parameters) != w.declared.Params {
		t.Errorf("sent %+v", sent)
	}
	if sent.Correlation != w.declared.Token.ID || sent.Key != string(w.declared.Attempt.Plan)+"/3" {
		t.Errorf("the tool knows the action as %s and %s", sent.Correlation, sent.Key)
	}
	if asked := w.planned; asked.Way != sent.Way || asked.Way.Version != "1.4.0" || asked.Target != mailbox ||
		asked.Resource != sent.Resource || string(asked.Parameters) != string(sent.Parameters) {
		t.Errorf("the adapter was asked about %+v before", asked)
	}
}

func TestOnlyWhoChecksThemGetsTokenAndReceipt(t *testing.T) {
	for name, each := range map[string]struct {
		class             string
		guarded, receives bool
	}{
		"a guardian":                        {"C", true, true},
		"a tool that checks them":           {"A", false, true},
		"a tool that keeps the correlation": {"B", false, false},
		"a tool that proves nothing":        {"C", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.admission.Manifest.Class, w.admission.Manifest.Guarded = each.class, each.guarded
			if !each.guarded {
				w.executor.Installation = connected(t, true)
			}
			if _, err := w.execute(w.order()); err != nil {
				t.Fatal(err)
			}
			if got := w.sent.Token != "" && w.sent.Receipt != nil; got != each.receives {
				t.Errorf("token %q, receipt %v", w.sent.Token, w.sent.Receipt)
			}
			if direct := w.sent.Way.Endpoint == "smtp://mail.example.org:465"; direct == each.guarded {
				t.Errorf("the way is %+v", w.sent.Way)
			}
		})
	}
}

// connected returns an installation in which no guardian stands before the mail gateway, and whose adapter learns
// for whom a mail is, or does not.
func connected(t *testing.T, learns bool) *installation.Installation {
	t.Helper()
	made, err := installation.New(nil,
		[]installation.Tool{{ID: "mail-gateway", Adapter: "k11-adapter-smtp", LearnsPerson: learns}},
		[]installation.Target{{Name: mailbox, Tool: "mail-gateway", DataClass: "internal"}})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// Whoever does not answer, or halts, stops the action before anything is used up. What one of them says too
// late is the same: its client returns an error then.
func TestWhatFailsBeforeTheTokenCostsNothing(t *testing.T) {
	for index, name := range before {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.failures[name] = down
			if _, err := w.execute(w.order()); !errors.Is(err, down) {
				t.Errorf("the answer is %v", err)
			}
			if !slices.Equal(w.asked, before[:index+1]) {
				t.Errorf("asked %q after %s has failed", w.asked, name)
			}
		})
	}
}

func TestARequestThatIsNotForThisDeclarationIsRefused(t *testing.T) {
	const other = "0194b0a0-0000-7000-8000-000000000099"
	for name, each := range map[string]struct {
		change func(w *world, order *execution.Order)
		wanted error
	}{
		"no token":           {func(_ *world, o *execution.Order) { o.Call.Token = nil }, declaration.ErrStep},
		"a token of no step": {func(_ *world, o *execution.Order) { o.Call.Token.Step = nil }, declaration.ErrStep},
		"another step token": {func(_ *world, o *execution.Order) { o.Call.Token.ID = other }, declaration.ErrStep},
		"another run":        {func(_ *world, o *execution.Order) { o.Call.Run = other }, declaration.ErrStep},
		"another purpose":    {func(_ *world, o *execution.Order) { o.Call.Purpose = "ingest" }, declaration.ErrStep},
		"another person": {
			func(_ *world, o *execution.Order) { o.Call.Token.Subject = "p-2" }, declaration.ErrUnknown,
		},
		"another agent": {
			func(_ *world, o *execution.Order) { o.Call.Token.Actor = &callctx.Actor{Subject: "a-2"} },
			declaration.ErrUnknown,
		},
		"a denied declaration": {
			func(w *world, _ *execution.Order) { w.declared.State = declaration.Denied }, declaration.ErrState,
		},
		"an executed declaration": {
			func(w *world, _ *execution.Order) { w.declared.State = declaration.Executed }, declaration.ErrState,
		},
		"an action token that has ended": {
			func(w *world, _ *execution.Order) { w.declared.Token.Expires = noon }, declaration.ErrState,
		},
		"other parameters": {
			func(_ *world, o *execution.Order) { o.Parameters = []byte(strings.Replace(toBen, "ben", "eve", 1)) },
			execution.ErrToken,
		},
		"parameters of no mail": {
			func(_ *world, o *execution.Order) { o.Parameters = []byte(`{"to": 7}`) }, execution.ErrToken,
		},
		"an action that is gone": {
			func(w *world, _ *execution.Order) { w.executor.Types = &actiontype.Catalogue{} }, declaration.ErrDenied,
		},
		"a target that is gone": {
			func(w *world, _ *execution.Order) { w.executor.Installation = &installation.Installation{} },
			declaration.ErrDenied,
		},
		"a tool that is not admitted any more": {
			func(w *world, _ *execution.Order) { w.admission = installation.Admission{} }, declaration.ErrDenied,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			order := w.order()
			each.change(w, &order)
			_, err := w.execute(order)
			if _, explained := errors.AsType[*actiontype.Fault](err); explained || !errors.Is(err, each.wanted) {
				t.Errorf("%v instead of %v", err, each.wanted)
			}
			if w.wasAsked("begin") || w.wasAsked("consume") || w.wasAsked("perform") {
				t.Errorf("asked %q", w.asked)
			}
		})
	}
}

// K03 lets people act on what is theirs. An adapter that does not learn whose the target is could take another one.
func TestAnOwnTargetWhoseOwnerTheToolDoesNotLearnIsNotReached(t *testing.T) {
	w := newWorld(t)
	w.admission.Manifest.Guarded, w.executor.Installation = false, connected(t, false)
	_, err := w.execute(w.order())
	if !errors.Is(err, declaration.ErrDenied) || !strings.HasSuffix(err.Error(), "owner_unknown") {
		t.Errorf("the answer is %v", err)
	}
	if !slices.Equal(w.asked, before[:4]) {
		t.Errorf("asked %q", w.asked)
	}
}

// K03 lets everybody open a ticket in their own name only. Even one that was allowed is not sent without it.
func TestATicketWhoseRequesterTheToolDoesNotLearnIsNotSent(t *testing.T) {
	const action = "ticket.create"
	w := newWorld(t)
	kind, _ := w.executor.Types.Type(action)
	ticket, err := kind.Normalise(
		[]byte(`{"system": "helpdesk", "title": "VPN", "description": "It does not connect."}`), mailbox)
	if err != nil {
		t.Fatal(err)
	}
	w.declared.Action, w.declared.Params = action, ticket.Hash()
	w.pass.Action, w.pass.Params = action, ticket.Hash()
	w.admission.ActionTypes, w.admission.Manifest.ActionTypes = []string{action}, []string{action}
	order := w.order()
	order.Parameters = ticket.JSON()
	_, err = w.execute(order)
	if !errors.Is(err, declaration.ErrDenied) || !strings.HasSuffix(err.Error(), "requester_unknown") {
		t.Errorf("the answer is %v", err)
	}
	if !slices.Equal(w.asked, before[:4]) {
		t.Errorf("asked %q", w.asked)
	}
}

func TestAnotherActionTokenIsRefused(t *testing.T) {
	for what, change := range map[string]func(*execution.Pass){
		"ID":          func(p *execution.Pass) { p.ID = wire.NewID() },
		"declaration": func(p *execution.Pass) { p.Declaration = wire.NewID() },
		"person":      func(p *execution.Pass) { p.Subject = "p-2" },
		"agent":       func(p *execution.Pass) { p.Acting = "" },
		"key":         func(p *execution.Pass) { p.Key = "the-key-of-somebody-else" },
		"action":      func(p *execution.Pass) { p.Action = "mail.draft" },
		"tool":        func(p *execution.Pass) { p.Tool = "mail-gateway@1.5.0" },
		"target":      func(p *execution.Pass) { p.Target = "smtp:mailbox/invoices" },
		"parameters":  func(p *execution.Pass) { p.Params = wire.SHA256(nil) },
		"time":        func(p *execution.Pass) { p.Expires = noon },
	} {
		w := newWorld(t)
		change(&w.pass)
		_, err := w.execute(w.order())
		if !errors.Is(err, execution.ErrToken) || !strings.HasSuffix(err.Error(), what) {
			t.Errorf("another %s: %v", what, err)
		}
		if w.wasAsked("admission") {
			t.Errorf("another %s: asked %q", what, w.asked)
		}
	}
}

// The rules can change between the decision and the execution, for example with an update of K11.
func TestAForbiddenContentTakesThePermissionBack(t *testing.T) {
	w := newWorld(t)
	w.book = book(t, "input.facts.recipients.count > 0")
	if _, err := w.execute(w.order()); !errors.Is(err, declaration.ErrDenied) {
		t.Fatalf("the answer is %v", err)
	}
	wanted := append(slices.Clone(before[:5]), "decided denied", "recant", "spent", "release")
	if !slices.Equal(w.asked, wanted) {
		t.Errorf("asked %q instead of %q", w.asked, wanted)
	}
	made := w.recanted[0].Decision
	if made.Result != rulebook.Deny || made.Step != declaration.StepRules || made.Facts == "" ||
		!slices.Equal(made.Rules, []string{"baseline.mail.never@1"}) || made.StepEvidence.Sequence != 2 {
		t.Errorf("denied with %+v", made)
	}
}

// A denial that is not proven or not stored is none. Nothing is sent, and the next request finds it again.
func TestADenialThatCannotBeKeptIsAnError(t *testing.T) {
	for _, name := range []string{"decided denied", "recant"} {
		w := newWorld(t)
		w.book, w.failures[name] = book(t, "input.facts.recipients.count > 0"), down
		if _, err := w.execute(w.order()); !errors.Is(err, down) || w.wasAsked("spent") || w.wasAsked("begin") {
			t.Errorf("%s: %v, asked %q", name, err, w.asked)
		}
	}
}

// raced are records in which another request begins while this one is checked.
type raced struct {
	*world

	rival execution.Execution
}

func (r raced) Begin(context.Context, execution.Execution) error {
	r.known = &r.rival
	return declaration.ErrState
}

func TestTwoRequestsAtTheSameMomentSendOnce(t *testing.T) {
	for name, each := range map[string]struct {
		content wire.Hash
		wanted  error
	}{
		"the same request":                  {newWorld(t).order().Content, execution.ErrSending},
		"another request with the same key": {wire.SHA256([]byte("two")), declaration.ErrOtherRequest},
	} {
		w := newWorld(t)
		w.executor.Records = raced{w, execution.Execution{State: execution.Sending, Content: each.content}}
		if _, err := w.execute(w.order()); !errors.Is(err, each.wanted) || w.wasAsked("consume") {
			t.Errorf("%s: %v, asked %q", name, err, w.asked)
		}
	}
}

func TestTheSameRequestGetsTheSameAnswer(t *testing.T) {
	w := newWorld(t)
	first, err := w.execute(w.order())
	if err != nil {
		t.Fatal(err)
	}
	w.known, w.asked = &first, nil
	again, err := w.execute(w.order())
	if err != nil || again.ID != first.ID || again.State != execution.Done {
		t.Errorf("%+v, %v", again, err)
	}
	if !slices.Equal(w.asked, []string{"known"}) {
		t.Errorf("asked %q", w.asked)
	}
	other := w.order()
	other.Content = wire.SHA256([]byte("two"))
	if _, err := w.execute(other); !errors.Is(err, declaration.ErrOtherRequest) {
		t.Errorf("another request with the same key: %v", err)
	}
	w.known = &execution.Execution{State: execution.Sending, Content: first.Content, Until: noon.Add(time.Minute)}
	if _, err := w.execute(w.order()); !errors.Is(err, execution.ErrSending) {
		t.Errorf("the same request while the action is on its way: %v", err)
	}
}
