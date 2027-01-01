package actions_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	unreachable  = "k11.unavailable.target"
	noCredential = "k11.unavailable.credential"
)

func TestAnActionBecomesOneRequest(t *testing.T) {
	w := newWorld(t)
	outcome, err := w.carrier.Perform(t.Context(), note())
	if err != nil || outcome.State != actions.Done || outcome.Status != "201" || len(w.sent) != 1 {
		t.Fatalf("%+v, %v, sent %d", outcome, err, len(w.sent))
	}
	const body = `{"content":"At noon.","location":"team-notes","name":"minutes.txt","overwrite":false}`
	sent := w.sent[0]
	if sent.Method != http.MethodPost || sent.Path != "/folders/team-notes/files" || string(sent.Body) != body {
		t.Errorf("sent %s %s %s", sent.Method, sent.Path, sent.Body)
	}
	for name, wanted := range map[string]string{
		"Authorization": stored, "Idempotency-Key": "plan/3", "X-Correlation-Id": used,
		"Mycelvion-Action-Token": "signed", "Mycelvion-Receipt": "receipt",
	} {
		if got := sent.Header.Values(name); !slices.Equal(got, []string{wanted}) {
			t.Errorf("%s has %q", name, got)
		}
	}
	if !slices.Equal(w.refs, []string{"secret/k11-adapter-rest/erp-payments"}) {
		t.Errorf("asked K18 for %q", w.refs)
	}
}

// A guardian reads one spelling only, and no parameter can lead to another path.
func TestAParameterInAPathHasOneSpelling(t *testing.T) {
	for invoice, wanted := range map[string]string{
		`"INV-7_a.~"`: "/invoices/INV-7_a.~/2", `"a b+ä"`: "/invoices/a%20b%2B%C3%A4/2",
		`"a&b=c"`: "/invoices/a%26b%3Dc/2",
		`"a/b"`:   "", `"a?b"`: "", `"a#b"`: "", `"a\\b"`: "", `"a%2Fb"`: "", `"a;b"`: "", `"a\nb"`: "",
		`"."`: "", `".."`: "", `""`: "",
		`null`: "", `true`: "", `["a"]`: "", `12`: "/invoices/12/2", `-0`: "", `1.0`: "", `1e2`: "",
		`9007199254740991`: "/invoices/9007199254740991/2", `9007199254740992`: "",
	} {
		w := newWorld(t)
		_, err := w.carrier.Perform(t.Context(), approval(invoice))
		if wanted == "" {
			code, detail := codeOf(err)
			if code != "k11.invalid.parameters" || !strings.HasPrefix(detail, "invoice ") || len(w.sent) != 0 {
				t.Errorf("%s: %v, sent %d", invoice, err, len(w.sent))
			}
			continue
		}
		if err != nil || len(w.sent) != 1 || w.sent[0].Path != wanted || string(w.sent[0].Body) != `{"amount":12.50}` {
			t.Errorf("%s: %v, sent %+v", invoice, err, w.sent)
		}
	}
}

// Whatever is known before is refused by the check already, and nothing is sent.
func TestWhatCannotBeSentIsRefusedBeforeTheTokenIsUsed(t *testing.T) {
	const notBuilt, parameters = "k11.unavailable.not_built", "k11.invalid.parameters"
	down, missing := api.Catalogue.New("unavailable.target"), api.Catalogue.New("unavailable.credential")
	silent := api.Catalogue.New("halted.keys")
	for name, each := range map[string]struct {
		change func(w *world, planned *actions.Planned)
		wanted string
	}{
		"another tool":    {func(_ *world, p *actions.Planned) { p.Connection.Tool = "crm" }, notBuilt},
		"another version": {func(_ *world, p *actions.Planned) { p.Connection.Version = "4.0.0" }, notBuilt},
		"no idempotency":  {func(_ *world, p *actions.Planned) { p.Connection.IdempotencyHeader = "" }, notBuilt},
		"no correlation":  {func(_ *world, p *actions.Planned) { p.Connection.CorrelationField = "" }, notBuilt},
		"no guardian before the tool": {func(w *world, p *actions.Planned) {
			p.Connection.Guardian, w.unguided = "", down
		}, notBuilt},
		"an own target": {func(w *world, p *actions.Planned) {
			p.Target, w.unguided = "files:drive/self", down
		}, notBuilt},
		"a content beside the parameters": {func(w *world, p *actions.Planned) {
			p.Parameters["attachments"], w.unguided = jsontext.Value(`[{"id": "one"}]`), down
		}, notBuilt},
		"a place without a resource": {func(_ *world, p *actions.Planned) { p.Resource = "" }, notBuilt},
		"no route":                   {func(_ *world, p *actions.Planned) { p.Action = "calendar.write" }, notBuilt},
		"route for another target": {func(_ *world, p *actions.Planned) {
			*p = approval(`"7"`).Planned
			p.Target = "erp:two"
		}, notBuilt},
		"two routes": {func(w *world, _ *actions.Planned) {
			w.routes.Routes = append(w.routes.Routes, w.routes.Routes[0])
		}, notBuilt},
		"no resource": {func(w *world, p *actions.Planned) {
			w.routes.Routes[0].Place, p.Resource = "", ""
		}, notBuilt},
		"another place": {func(_ *world, p *actions.Planned) { p.Resource = "Team-notes" }, parameters},
		"the name of the target": {func(_ *world, p *actions.Planned) {
			p.Parameters["location"] = jsontext.Value(`"files:team-notes"`)
		}, parameters},
		"no place": {func(_ *world, p *actions.Planned) { delete(p.Parameters, "location") }, parameters},
		"too large": {func(_ *world, p *actions.Planned) {
			p.Parameters["content"] = jsontext.Value(`"` + strings.Repeat("a", 1<<20) + `"`)
		}, parameters},
		"more than a request without a body holds": {func(_ *world, p *actions.Planned) {
			p.Action, p.Target = "payment.cancel", "erp:one"
			p.Parameters = actions.Parameters{"payment": jsontext.Value(`7`), "reason": jsontext.Value(`"twice"`)}
		}, parameters},
		"no guardian":         {func(w *world, _ *actions.Planned) { w.unguided = down }, unreachable},
		"no credential":       {func(w *world, _ *actions.Planned) { w.unknown = missing }, noCredential},
		"a credential in two": {func(w *world, _ *actions.Planned) { w.value = "two\nlines" }, noCredential},
		"an open credential":  {func(w *world, _ *actions.Planned) { w.value = stored + " " }, noCredential},
		"no answer of K18":    {func(w *world, _ *actions.Planned) { w.unknown = silent }, "k11.halted.keys"},
	} {
		t.Run(name, func(t *testing.T) {
			w, decided := newWorld(t), note()
			each.change(w, &decided.Planned)
			checked, _ := codeOf(w.carrier.Check(t.Context(), decided.Planned))
			outcome, err := w.carrier.Perform(t.Context(), decided)
			performed, _ := codeOf(err)
			if checked != each.wanted || performed != each.wanted || outcome.State != "" || len(w.sent) != 0 {
				t.Errorf("check %q, perform %q with %+v, sent %d", checked, performed, outcome, len(w.sent))
			}
		})
	}
}

func TestWithoutTimeForTheToolNothingIsSent(t *testing.T) {
	for left, wanted := range map[time.Duration]string{time.Second: "k11.unavailable.deadline", time.Minute: ""} {
		w := newWorld(t)
		ctx, cancel := context.WithTimeout(t.Context(), left)
		_, err := w.carrier.Perform(ctx, note())
		cancel()
		if code, _ := codeOf(err); code != wanted || (len(w.sent) == 1) != (wanted == "") {
			t.Errorf("with %s left: %v, sent %d", left, err, len(w.sent))
		}
	}
}

func TestACheckSendsNothing(t *testing.T) {
	w := newWorld(t)
	if err := w.carrier.Check(t.Context(), note().Planned); err != nil || len(w.sent) != 0 {
		t.Errorf("%v, sent %d", err, len(w.sent))
	}
	// The guardian may have got other routes since the check.
	w.routes.Routes = w.routes.Routes[1:]
	if _, err := w.carrier.Perform(t.Context(), note()); err == nil || len(w.sent) != 0 || w.asked != 2 {
		t.Errorf("%v, sent %d, asked %d times", err, len(w.sent), w.asked)
	}
}

// The operator has said that the parameter names something inside the target.
func TestAPlaceInsideTheTargetIsNotCompared(t *testing.T) {
	w, decided := newWorld(t), note()
	w.routes = actions.Routes{}
	inside := strings.Replace(guide, `"place"`, `"place_inside"`, 1)
	if err := json.Unmarshal([]byte(inside), &w.routes); err != nil {
		t.Fatal(err)
	}
	decided.Parameters["location"] = jsontext.Value(`"minutes/2027"`)
	if outcome, err := w.carrier.Perform(t.Context(), decided); err != nil || outcome.State != actions.Done {
		t.Errorf("%+v, %v", outcome, err)
	}
}

func TestWithoutItsProofsAnActionIsNotSent(t *testing.T) {
	for wanted, change := range map[string]func(decided *actions.Decided){
		"k11.invalid.request":       func(decided *actions.Decided) { decided.Token = "" },
		"k11.unavailable.not_built": func(decided *actions.Decided) { decided.Bodies = make([]jsontext.Value, 1) },
	} {
		w, decided := newWorld(t), note()
		change(&decided)
		_, err := w.carrier.Perform(t.Context(), decided)
		if code, _ := codeOf(err); code != wanted || len(w.sent) != 0 {
			t.Errorf("%v instead of %s, sent %d", err, wanted, len(w.sent))
		}
	}
}

func TestWhatTheToolSays(t *testing.T) {
	for status, wanted := range map[int]actions.State{
		200: actions.Done, 201: actions.Done, 204: actions.Done, 202: actions.Unresolved, 207: actions.Unresolved,
		301: actions.Unresolved, 400: actions.Failed, 401: actions.Failed, 422: actions.Failed,
		// The first request with the same key may still be at work.
		408: actions.Unresolved, 409: actions.Unresolved,
		500: actions.Unresolved, 502: actions.Unresolved, 503: actions.Unresolved,
	} {
		w := newWorld(t)
		w.answer.Status = status
		outcome, err := w.carrier.Perform(t.Context(), note())
		if err != nil || outcome.State != wanted || outcome.Block != nil || len(w.sent) != 1 {
			t.Errorf("%d: %+v, %v, sent %d", status, outcome, err, len(w.sent))
		}
		if isRefused := len(w.refused) == 1; isRefused != (status == 401) {
			t.Errorf("%d: K18 hears %d times that the credential does not count", status, len(w.refused))
		}
	}
}

// Without a key no other request of the step can be behind the answer.
func TestAConflictWithoutAnIdempotencyKeyIsARefusal(t *testing.T) {
	for status, wanted := range map[int]actions.State{408: actions.Unresolved, 409: actions.Failed} {
		w, decided := newWorld(t), note()
		w.routes.IdempotencyHeader, decided.Connection.IdempotencyHeader = "", ""
		w.answer.Status = status
		outcome, err := w.carrier.Perform(t.Context(), decided)
		if err != nil || outcome.State != wanted || len(w.sent) != 1 {
			t.Errorf("%d: %+v, %v, sent %d", status, outcome, err, len(w.sent))
		}
	}
}

// A tool without a guardian gets no proofs, so the unit must not ask for them first.
func TestAToolWithoutAGuardianIsNotBuilt(t *testing.T) {
	w, decided := newWorld(t), note()
	decided.Connection.Guardian, decided.Token, decided.Receipt = "", "", ""
	_, err := w.carrier.Perform(t.Context(), decided)
	if code, _ := codeOf(err); code != "k11.unavailable.not_built" || w.asked != 0 || len(w.sent) != 0 {
		t.Errorf("%v, asked %d times, sent %d", err, w.asked, len(w.sent))
	}
}

func TestALostAnswerIsUnresolved(t *testing.T) {
	for name, answer := range map[string]actions.Answer{
		"no answer":                {Kind: actions.Lost, Cause: errors.New("the connection ended")},
		"stopped without a reason": {Kind: actions.Stopped, Token: used},
	} {
		w := newWorld(t)
		w.answer = answer
		outcome, err := w.carrier.Perform(t.Context(), note())
		if err != nil || outcome != (actions.Outcome{State: actions.Unresolved}) || len(w.sent) != 1 {
			t.Errorf("%s: %+v, %v, sent %d", name, outcome, err, len(w.sent))
		}
	}
}

// A guardian that has stopped a request has sent nothing. Only its judgement about this action is a block.
func TestWhatAGuardianHasStopped(t *testing.T) {
	for name, each := range map[string]struct {
		code   string
		class  problem.Class
		token  wire.ID
		wanted string
	}{
		"a block":                      {"k20.forbidden.limit", problem.Forbidden, used, ""},
		"a token nobody can read":      {"k20.forbidden.token_invalid", problem.Forbidden, "", unreachable},
		"about another token":          {"k20.forbidden.limit", problem.Forbidden, another, unreachable},
		"a sender that it cannot know": {"k20.forbidden.edge", problem.Forbidden, "", unreachable},
		"a halt":                       {"k20.halted.halt", problem.Halted, used, "k11.halted.provider"},
		"a tool that is down":          {"k20.unavailable.target", problem.Unavailable, used, unreachable},
	} {
		w := newWorld(t)
		w.answer = actions.Answer{
			Kind: actions.Stopped, Problem: &problem.Problem{Code: each.code, Class: each.class}, Token: each.token,
		}
		outcome, err := w.carrier.Perform(t.Context(), note())
		if each.wanted == "" {
			wanted := actions.Block{Reason: "limit", Token: used}
			if err != nil || outcome.State != actions.Blocked || outcome.Block == nil || *outcome.Block != wanted {
				t.Errorf("%s: %+v, %v", name, outcome, err)
			}
			continue
		}
		failure, is := problem.As(err)
		if !is || failure.Code != each.wanted || failure.First().Code != each.code || outcome.State != "" {
			t.Errorf("%s: %+v, %v", name, outcome, err)
		}
	}
}
