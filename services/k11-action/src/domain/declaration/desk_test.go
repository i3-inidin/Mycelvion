package declaration_test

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
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

func TestEverybodyIsAskedInTheFixedOrder(t *testing.T) {
	w := newWorld(t)
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	wanted := []string{
		"begin", "declared", "catalogue", "admission", "k03", "k16", "rules", "earlier", "referrals", "adapter",
		"decided", "k19", "end",
	}
	if !slices.Equal(w.asked, wanted) {
		t.Errorf("asked %q instead of %q", w.asked, wanted)
	}
	if made.State != declaration.Allowed || made.Token.Text != "signed" || made.Decision.Result != rulebook.Allow {
		t.Errorf("state %s, token %q, result %q", made.State, made.Token.Text, made.Decision.Result)
	}
	w.restsOn(made.Decision)
	if len(w.ended) != 1 || w.ended[0].Token.ID != made.Token.ID || w.ended[0].Reservation == "" {
		t.Errorf("stored %+v", w.ended)
	}
	if w.order.Mode != "write" || w.order.Lifetime != 2*time.Minute || w.order.Access.PolicyVersion != "7" {
		t.Errorf("order for the token: %+v", w.order)
	}
}

func TestTheQuestionsSayWhatTheTargetIs(t *testing.T) {
	w := newWorld(t)
	if _, err := w.declare(mail()); err != nil {
		t.Fatal(err)
	}
	asked := w.question
	attributes := asked.Resource.Attributes
	if asked.Action != "mail.send" || asked.Resource.Type != "Target" || asked.Resource.ID != mailbox {
		t.Errorf("K03 was asked for %s on %+v", asked.Action, asked.Resource)
	}
	// The mailbox is Anna's own, so it belongs to her and to the area of the call. Its class counts,
	// because it needs more protection than what the agent has put into the mail.
	if attributes["owner"] != anna || attributes["area"] != wire.Area("finance") || asked.DataClass != "internal" {
		t.Errorf("attributes %v, data class %s", attributes, asked.DataClass)
	}
	if !slices.Equal(w.needs.Recipients, []string{"ben@example.org"}) || w.needs.Quantities["mail.per-agent-day"] != 1 {
		t.Errorf("K16 was asked for %+v", w.needs)
	}
}

// The adapter is asked about exactly the action that the token will be for, so that nobody gets one for an action
// that no request to the tool can hold.
func TestTheAdapterSaysWhetherAnActionCanBeSent(t *testing.T) {
	w := newWorld(t)
	w.admission.Manifest.Endpoint = "smtp://mail.example.org:465"
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	wanted := installation.Way{
		Adapter: "k11-adapter-smtp", Tool: "mail-gateway", Version: "1.4.0", Endpoint: "smtp://mail.example.org:465",
	}
	if asked := w.planned; asked.Way != wanted || asked.Action != "mail.send" || asked.Target != mailbox ||
		wire.SHA256(asked.Parameters) != made.Params {
		t.Errorf("asked about %+v", asked)
	}
}

// K03 takes only a person for an owner and refuses any other question.
func TestAServiceAccountOwnsNoTarget(t *testing.T) {
	w, wish := newWorld(t), mail()
	wish.Call.Token.Subject = "sa-mailroom"
	if _, err := w.declare(wish); err != nil {
		t.Fatal(err)
	}
	attributes := w.question.Resource.Attributes
	if owner, owned := attributes["owner"]; owned || attributes["area"] != wire.Area("finance") {
		t.Errorf("owner %v, attributes %v", owner, attributes)
	}
}

func TestAFailureDecidesNothing(t *testing.T) {
	down := errors.New("no answer")
	for _, name := range []string{
		"begin", "declared", "catalogue", "admission", "k03", "k16", "rules", "earlier", "referrals", "adapter",
		"decided", "k19", "end",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.failures[name] = down
			made, err := w.declare(mail())
			if !errors.Is(err, down) || made.Token.Text != "" || made.State != "" {
				t.Fatalf("%v, and the declaration %+v", err, made)
			}
			if len(w.ended) != 0 {
				t.Errorf("a decision was stored: %+v", w.ended)
			}
			// Nobody is asked after the failure, but what others hold for the declaration is given back.
			after := w.asked[slices.Index(w.asked, name)+1:]
			var wanted []string
			if name == "end" {
				wanted = append(wanted, "revoke")
			}
			if w.needs.Tool != "" && name != "k16" {
				wanted = append(wanted, "release")
			}
			if name != "begin" {
				wanted = append(wanted, "stop")
			}
			if !slices.Equal(after, wanted) {
				t.Errorf("after the failure %q instead of %q", after, wanted)
			}
		})
	}
}

// The evidence chain says it, or K19 has given the only token of the attempt. Without the decision in the database
// the attempt would stay open, and the same request would be decided once more.
func TestWhatIsProvenIsStoredWithoutTheCaller(t *testing.T) {
	for name, each := range map[string]struct {
		last    string
		allowed bool
		rules   []*rulebook.Rule
		wanted  declaration.State
	}{
		"a denial":       {"decided", false, nil, declaration.Denied},
		"a question":     {"decided", true, []*rulebook.Rule{asking(t, "finance.mail.read", 0)}, declaration.Referred},
		"a token of K19": {"k19", true, nil, declaration.Allowed},
	} {
		t.Run(name, func(t *testing.T) {
			w, wish := newWorld(t, each.rules...), mail()
			reachable, leave := context.WithCancel(t.Context())
			ctx, cancel := callctx.With(reachable, wish.Call)
			defer cancel()
			w.allowed, w.last, w.leave = each.allowed, each.last, leave
			made, err := w.desk.Declare(ctx, wish)
			if err != nil || made.State != each.wanted || len(w.ended) != 1 || w.ended[0].State != each.wanted {
				t.Fatalf("%+v, %v, stored %+v", made, err, w.ended)
			}
			if w.wasAsked("stop") || w.wasAsked("revoke") || w.wasAsked("release") != (w.opened[0] != nil) {
				t.Errorf("asked %q", w.asked)
			}
		})
	}
}

func TestAPersonWithoutAnAgentNeedsNoAutonomy(t *testing.T) {
	w, wish := newWorld(t), mail()
	w.admission.Autonomy = installation.Assist
	wish.Call.Token.Actor, wish.Call.Token.Autonomy = nil, ""
	if made, err := w.declare(wish); err != nil || made.State != declaration.Allowed || made.Acting != "" {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestADeclarationIsAboutTheStepOfItsToken(t *testing.T) {
	cited := wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)}
	cases := map[string]func(wish *declaration.Wish){
		"no token":                         func(wish *declaration.Wish) { wish.Call.Token = nil },
		"a token without a step":           func(wish *declaration.Wish) { wish.Call.Token.Step = nil },
		"another plan":                     func(wish *declaration.Wish) { wish.Plan = wire.NewID() },
		"another step":                     func(wish *declaration.Wish) { wish.Step = 4 },
		"another target":                   func(wish *declaration.Wish) { wish.Target = invoices },
		"a first attempt that is a second": func(wish *declaration.Wish) { wish.RetryOf = cited },
		"a second attempt without a first": func(wish *declaration.Wish) { wish.Call.Token.Step.Attempt = 2 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			w, wish := newWorld(t), mail()
			change(&wish)
			if _, err := w.declare(wish); !errors.Is(err, declaration.ErrStep) {
				t.Errorf("%v", err)
			}
			if len(w.asked) != 0 {
				t.Errorf("asked %q", w.asked)
			}
		})
	}
}

func TestWhatCannotBeCheckedIsNotDeclared(t *testing.T) {
	w := newWorld(t)
	attached := strings.Replace(toBen, `"body"`,
		`"attachments": [{"name": "a.pdf", "passage_or_object": "k09:1"}], "body"`, 1)
	starts := mail()
	starts.Action, starts.Parameters = "workflow.start", []byte(`{"definition": "leave@1", "inputs": {"days": 3}}`)
	withFile, withMemory, wrong := mail(), mail(), mail()
	withFile.Parameters, withMemory.Memory = []byte(attached), []wire.ID{wire.NewID()}
	wrong.Parameters = []byte(`{"to": ["ben@example.org"], "subject": "Lunch"}`)
	for _, wish := range []declaration.Wish{starts, withFile, withMemory} {
		if _, err := w.declare(wish); !errors.Is(err, declaration.ErrNotBuilt) {
			t.Errorf("%s %s: %v", wish.Action, wish.Parameters, err)
		}
	}
	var fault *actiontype.Fault
	if _, err := w.declare(wrong); !errors.As(err, &fault) {
		t.Errorf("parameters without a body: %v", err)
	}
	if len(w.asked) != 0 {
		t.Errorf("asked %q", w.asked)
	}
}

func TestTheSameRequestGetsTheSameAnswer(t *testing.T) {
	w := newWorld(t)
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	w.known, w.asked = &made, nil
	again, err := w.declare(mail())
	if err != nil || again.ID != made.ID || again.Token != made.Token || !slices.Equal(w.asked, []string{"begin"}) {
		t.Errorf("%+v, %v, asked %q", again, err, w.asked)
	}
	w.desk.Now = func() time.Time { return made.Token.Expires }
	if late, err := w.declare(mail()); err != nil || late.State != declaration.Expired || late.Token.Text != "" {
		t.Errorf("after the end of the token: %+v, %v", late, err)
	}
}

func TestOnlyWhoDeclaredFindsADeclaration(t *testing.T) {
	w := newWorld(t)
	made, err := w.declare(mail())
	if err != nil {
		t.Fatal(err)
	}
	w.known = &made
	if found, err := w.desk.Find(t.Context(), made.ID, token()); err != nil || found.ID != made.ID {
		t.Errorf("%+v, %v", found, err)
	}
	other, alone, elsewhere := token(), token(), token()
	other.Subject = "p-01h2xcejqtf2nbrexx3vqjhp42"
	alone.Actor, elsewhere.Area = nil, "sales"
	for _, each := range []*callctx.Token{other, alone, elsewhere, nil} {
		if _, err := w.desk.Find(t.Context(), made.ID, each); !errors.Is(err, declaration.ErrUnknown) {
			t.Errorf("%+v finds it: %v", each, err)
		}
	}
}
