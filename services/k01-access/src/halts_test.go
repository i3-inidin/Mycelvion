// How people order halts and end them, as their browser sees it. K14 decides and acts.

package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

// withHalts are the operations with which people order halts and end them, each with the member that has the
// answer of K14. K14 has the same names.
var withHalts = map[string]string{
	"listHalts": "halts", "listHaltScopes": "scopes", "getHalt": "halt",
	"orderHalt": "halt", "confirmHalt": "halt", "releaseHalt": "halt",
}

// reachesK14 checks that K14 answers an operation, and that the person learns the time as well.
func (e *entrance) reachesK14(proof []string, id string) {
	e.t.Helper()
	answer, text := e.through(proof, id, answering{"k14", id, "operations"})
	var members map[string]jsontext.Value
	if err := json.Unmarshal([]byte(text), &members); err != nil {
		e.t.Fatalf("%s: %v in %s", id, err, text)
	}
	given, wanted := members[withHalts[id]], jsontext.Value(answer)
	if given.Canonicalize() != nil || wanted.Canonicalize() != nil || string(given) != string(wanted) ||
		len(members["now"]) == 0 {
		e.t.Errorf("%s: %s", id, text)
	}
}

// A halt that nobody can end would be the end of the installation.
func TestPeopleReachK14DuringEveryHalt(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	for _, part := range [][]halt.Halt{
		nil,
		{{Scope: halt.Area, Target: "default"}},
		{{Scope: halt.Installation}},
		{{Scope: halt.System}},
	} {
		entrance.kernel.Halts.Set(part...)
		if !awaited(func() bool { return (entrance.standstill() == "[]") == (part == nil) }) {
			t.Fatalf("%v: the unit does not hear of it", part)
		}
		for id := range withHalts {
			entrance.reachesK14(proof, id)
		}
	}
}

// Of what people ask for, a halt leaves nothing but the halts themselves and the session, also a new one. A new
// operation is not among them by accident.
func TestDuringAHaltOnlyHaltsAndSessionsAreLeft(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	entrance.halt()
	halted := func(id string) bool {
		operation, found := api.API.Operation(id)
		if !found {
			operation, _ = api.Web.Operation(id)
		}
		request, err := sample.NewRequest(operation)
		if err != nil {
			t.Fatal(err)
		}
		target, err := operation.URL(request.Path, request.Query)
		if err != nil {
			t.Fatal(err)
		}
		header := append([]string{repeatable, "one"}, proof...)
		response, text := entrance.send(operation.Method, target, string(request.Body), header...)
		return response.StatusCode == http.StatusServiceUnavailable && strings.Contains(text, `"k01.halted.halt"`)
	}
	for _, operation := range api.API.Operations() {
		if _, left := withHalts[operation.ID]; halted(operation.ID) == left {
			t.Errorf("%s works: %t", operation.ID, left)
		}
	}
	ofBrowser := []string{"signIn", "signedIn", "signOut"} // each of them ends the session
	for _, operation := range api.Web.Operations() {
		if !slices.Contains(ofBrowser, operation.ID) && halted(operation.ID) {
			t.Errorf("%s does not work", operation.ID)
		}
	}
	entrance.anotherBrowser()
	entrance.signIn()
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	proof = []string{"Mycelvion-CSRF", own.Proof}
	entrance.reachesK14(proof, "listHalts")
	response, text := entrance.send(http.MethodDelete, "/web/v1/session", "", proof...)
	if response.StatusCode != http.StatusNoContent {
		t.Errorf("signing out: status %d, %s", response.StatusCode, text)
	}
}

// The state of the halts does not reach K01, so everything counts as halted.
func TestPeopleReachK14WhenNobodyKnowsWhatIsHalted(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Halts.Silence()
	entrance := enterAt(t, kernel, nil)
	entrance.signIn()
	if told := entrance.standstill(); told != `[{"scope":"unknown","effect":"stop"}]` {
		t.Errorf("the application learns %s", told)
	}
	if status, refused := entrance.ask(http.MethodGet, ownPath, ""); refused.Code != "k01.halted.halt_state" {
		t.Errorf("the person works: status %d, %+v", status, refused)
	}
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	entrance.reachesK14([]string{"Mycelvion-CSRF", own.Proof}, "listHalts")
}

// orders sends the order of a halt. It returns the status, and the code of an error or whether the target is
// there.
func (e *entrance) orders(proof []string, scope halt.Scope, target string) (int, string) {
	e.t.Helper()
	wish := map[string]any{"scope": scope, "effect": "stop", "reason": map[string]string{"code": "incident"}}
	if target != "" {
		wish["target"] = target
	}
	body, err := json.Marshal(wish)
	if err != nil {
		e.t.Fatal(err)
	}
	header := append([]string{repeatable, "one-order"}, proof...)
	response, text := e.send(http.MethodPost, "/api/v1/halts", string(body), header...)
	var found struct {
		Code   string `json:"code"`
		Target string `json:"target_check"`
	}
	if err := json.Unmarshal([]byte(text), &found); err != nil {
		e.t.Fatalf("%v in %s", err, text)
	}
	return response.StatusCode, found.Code + found.Target
}

// Whoever wants to stop something has to know what to do next.
func TestARefusalOfK14SaysWhatHoldsNow(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	k14 := entrance.behind["k14"]
	for reason, expected := range map[string]struct {
		status int
		code   string
	}{
		"forbidden.denied":      {http.StatusForbidden, "k01.forbidden.denied"},
		"halted.provider":       {http.StatusServiceUnavailable, "k01.halted.undecided"},
		"halted.evidence":       {http.StatusServiceUnavailable, "k01.halted.undecided"},
		"halted.keys":           {http.StatusServiceUnavailable, "k01.halted.keys"},
		"halted.no_majority":    {http.StatusServiceUnavailable, "k01.halted.halt_state"},
		"unavailable.deadline":  {http.StatusServiceUnavailable, "k01.halted.halt_state"},
		"conflict.same_person":  {http.StatusConflict, "k01.conflict.same_person"},
		"conflict.halt_state":   {http.StatusConflict, "k01.conflict.halt_state"},
		"conflict.halt_changed": {http.StatusConflict, "k01.conflict.halt_changed"},
		"conflict.halt_limit":   {http.StatusConflict, "k01.conflict.halt_limit"},
		"conflict.idempotency":  {http.StatusConflict, "k01.conflict.idempotency"},
		"invalid.not_found":     {http.StatusNotFound, "k01.invalid.not_found"},
		"unavailable.not_built": {http.StatusNotImplemented, "k01.unavailable.not_built"},
	} {
		class, _, _ := strings.Cut(reason, ".")
		k14.on("orderHalt", refusing(problem.Class(class), expected.status, "k14."+reason, "As K14 says"))
		if status, code := entrance.orders(proof, halt.Area, "default"); status != expected.status ||
			code != expected.code {
			t.Errorf("%s: status %d, %s", reason, status, code)
		}
	}
	entrance, proof = signedIn(t, map[string]string{"K14_ADDRESS": "https://127.0.0.1:1"})
	if status, code := entrance.orders(proof, halt.Area, "default"); code != "k01.halted.halt_state" {
		t.Errorf("without K14: status %d, %s", status, code)
	}
}

// Nothing gets to K14 that its contract does not allow, or that another page has sent.
func TestK14GetsOnlyWhatThePersonMeans(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	at := "/api/v1/halts/" + string(wire.NewID())
	for body, path := range map[string]string{
		`{"revision":1,"justification":"too short"}`:          "/release",
		`{"justification":"The tool is repaired and tested"}`: "/release",
		`{}`: "/confirmations",
	} {
		response, text := entrance.send(http.MethodPost, at+path, body, proof...)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s with %s: status %d, %s", path, body, response.StatusCode, text)
		}
	}
	response, _ := entrance.send(http.MethodPost, at+"/confirmations", `{"revision":1}`)
	if response.StatusCode != http.StatusForbidden {
		t.Errorf("a confirmation without the proof of the application: status %d", response.StatusCode)
	}
	k14, page := entrance.behind["k14"], "before="+string(wire.NewID())+"&limit=2&state=active"
	if asked := k14.requests; len(asked) != 0 {
		t.Errorf("K14 gets %s", asked[0].Operation.ID)
	}
	k14.answers("listHalts", http.StatusOK)
	entrance.open(http.MethodGet, "/api/v1/halts?"+page+"&other=7")
	if query := k14.last().Query.Encode(); query != page {
		t.Errorf("K14 is asked for %s", query)
	}
}

// An order can name something that is not there, and stops nothing then. K01 says so, but holds no order back.
func TestAnOrderSaysWhetherItsTargetIsThere(t *testing.T) {
	const tool = "erp-payments"
	entrance, proof := signedIn(t, nil)
	entrance.behind["k14"].answers("orderHalt", http.StatusCreated)
	says := func(what string, scope halt.Scope, target, expected string) {
		t.Helper()
		if status, found := entrance.orders(proof, scope, target); status != http.StatusCreated || found != expected {
			t.Errorf("%s: status %d, %q", what, status, found)
		}
	}
	says("everything", halt.Installation, "", "")
	says("the area of the person", halt.Area, "default", "found")
	says("another area", halt.Area, "works", "not_checked")
	says("a kind of action", halt.ActionType, "mail.send", "not_checked")
	says("an agent, and K02 does not say", halt.Agent, "a-01h2xcejqtf2nbrexx3vqjhp42", "not_checked")

	registry := entrance.behind["k04"]
	entry := jsontext.Value(registry.sample("getEntry", http.StatusOK).Body)
	registry.on("listEntries", func(_ context.Context, request *server.Request) (*server.Answer, error) {
		if request.Query.Get("kind") != "tool" || request.Query.Get("subject") != tool {
			return server.JSON(http.StatusOK, []jsontext.Value{}), nil
		}
		return server.JSON(http.StatusOK, []jsontext.Value{entry}), nil
	})
	says("a tool", halt.Tool, tool, "found")
	says("a tool that K04 does not know", halt.Tool, "erp-payment", "not_found")
	k14 := entrance.behind["k14"]
	ordered := k14.sample("orderHalt", http.StatusCreated)
	k14.on("orderHalt", func(context.Context, *server.Request) (*server.Answer, error) {
		time.Sleep(1200 * time.Millisecond) // longer than K01 looks for a target
		return &server.Answer{Status: http.StatusCreated, Raw: ordered.Body, MediaType: ordered.MediaType}, nil
	})
	says("a tool that K04 does not know, and K14 takes its time", halt.Tool, "erp-payment", "not_found")
	k14.answers("orderHalt", http.StatusCreated)
	registry.refuses("listEntries", "halted.halt")
	says("a tool while K04 is halted", halt.Tool, tool, "not_checked")
	registry.on("listEntries", func(ctx context.Context, _ *server.Request) (*server.Answer, error) {
		<-ctx.Done()
		return nil, context.Cause(ctx)
	})
	says("a tool while K04 takes its time", halt.Tool, tool, "not_checked")
}

// A halt with a name that nobody compares it with would be in force and stop nothing. Every component compares
// that of a tool with its ID, the subject of its entry at K04.
func TestAnOrderWithTheWrongKindOfNameIsRefused(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	for scope, target := range map[halt.Scope]string{
		halt.Tool: string(wire.NewID()), halt.Agent: string(wire.NewID()), halt.ActionType: "send",
	} {
		status, code := entrance.orders(proof, scope, target)
		if status != http.StatusBadRequest || code != "k01.invalid.request" {
			t.Errorf("a halt of the scope %s for %s: status %d, %q", scope, target, status, code)
		}
	}
	if asked := entrance.behind["k14"].requests; len(asked) != 0 {
		t.Errorf("K14 gets %s", asked[0].Body)
	}
}

func TestWhoeverHasAskedForMuchCanStillHalt(t *testing.T) {
	entrance, proof := signedIn(t, map[string]string{"CALLS_PER_MINUTE": "1"})
	entrance.refused(1, http.MethodGet, ownPath, "")
	entrance.reachesK14(proof, "orderHalt")
}
