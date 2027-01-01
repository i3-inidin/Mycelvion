package main

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/api"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

// The people of the tests. K03 allows the last one nothing.
const (
	anna = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	bert = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	cleo = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp43")
)

const release = "k14.release"

// installation is a trust kernel with K14, and people who use it through K01.
type installation struct {
	*testing.T
	kernel *trusttest.Kernel
	// unit is the only instance, if there is only one.
	unit    *trusttest.Unit
	address string
	people  map[wire.Pseudonym]*client.Client
}

// newInstallation starts a single node with some settings besides the usual ones of a test.
func newInstallation(t *testing.T, special map[string]string) *installation {
	t.Helper()
	return startWith(t, trusttest.New(t), special)
}

// startWith starts a single node with a trust kernel to which the test has added something.
func startWith(t *testing.T, kernel *trusttest.Kernel, special map[string]string) *installation {
	t.Helper()
	all := settings(t)
	maps.Copy(all, special)
	unit := kernel.Start(component(), all)
	started := answering(t, kernel, unit.Address())
	started.unit = unit
	return started
}

// answering returns an installation in which K14 answers at an address.
func answering(t *testing.T, kernel *trusttest.Kernel, address string) *installation {
	t.Helper()
	kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Subject != cleo })
	i := &installation{T: t, kernel: kernel, address: address, people: map[wire.Pseudonym]*client.Client{}}
	for _, person := range []wire.Pseudonym{anna, bert, cleo} {
		i.people[person] = kernel.Client("k01",
			client.Provider{Workload: "k14", Address: address, Contract: api.Halt},
			kernel.Issuer.Session(callctx.Token{Subject: person}))
	}
	return i
}

// signedIn returns the context of a request that a person makes.
func (i *installation) signedIn(person wire.Pseudonym) context.Context {
	call := callctx.NewCall("operations")
	call.Token = &callctx.Token{Subject: person}
	ctx, cancel := callctx.With(i.Context(), call)
	i.Cleanup(cancel)
	return ctx
}

// ask lets a person use an operation and returns the code of the refusal, if there is one.
func (i *installation) ask(person wire.Pseudonym, operation string, about wire.ID, body, answer any) string {
	i.Helper()
	input := client.Input{Body: body}
	if about != "" {
		input.Path = map[string]string{"halt": string(about)}
	}
	if order, is := body.(orders.Wish); is {
		input.Header = http.Header{"Idempotency-Key": {order.Key}}
	}
	_, err := i.people[person].Call(i.signedIn(person), operation, input, answer)
	if err == nil {
		return ""
	}
	received, answered := client.Received(err)
	if !answered {
		i.Fatal(err)
	}
	return received.Code
}

// expect lets a person use an operation and checks where it leads: to a halt in a phase, or to an error.
func (i *installation) expect(
	person wire.Pseudonym, operation string, about wire.ID, body any, want string,
) halts.Halt {
	i.Helper()
	var found halts.Halt
	code := i.ask(person, operation, about, body, &found)
	if code == "" {
		code = string(found.State)
	}
	if code != want {
		i.Errorf("%s: %q instead of %q", operation, code, want)
	}
	return found
}

// state returns the halts in force as every component sees them.
func (i *installation) state() halt.State {
	i.Helper()
	var state halt.State
	calls := i.kernel.Client("k09", halt.Provider(i.address), nil)
	if _, err := calls.Call(servicetest.Run(i.T), "getState", client.Input{}, &state); err != nil {
		i.Fatal(err)
	}
	return state
}

// stops returns what the halts in force stop.
func (i *installation) stops() []string {
	i.Helper()
	var effects []string
	for _, each := range i.state().Halts {
		effects = append(effects, each.Effect)
	}
	return effects
}

// wish returns an order with a key of its own.
func wish(scope halts.Scope, target string) orders.Wish {
	return orders.Wish{
		Key: string(wire.NewID()), Scope: scope, Target: target, Effect: halts.Stop,
		Reason: halts.Reason{Code: "incident", Text: "offers go out twice"},
	}
}

// seen is the body of a confirmation of a halt as the person has seen it.
func seen(halt halts.Halt) map[string]any {
	return map[string]any{"revision": halt.Revision}
}

// consent is the body of a release of a halt as the person has seen it.
func consent(halt halts.Halt) map[string]any {
	return map[string]any{"revision": halt.Revision, "justification": "the offers are corrected"}
}

// Two people halt the installation and release it again. Every component sees it, and both signatures of
// K18 cover the release.
func TestTwoPeople(t *testing.T) {
	i := newInstallation(t, nil)
	pending := i.expect(anna, "orderHalt", "", wish(halts.Installation, ""), "pending")
	id := pending.ID
	if effects := i.stops(); len(effects) != 0 {
		t.Errorf("one person stops %v", effects)
	}
	i.expect(anna, "confirmHalt", id, seen(pending), "k14.conflict.same_person")
	i.expect(cleo, "confirmHalt", id, seen(pending), "k14.forbidden.denied")
	page := i.expect(bert, "confirmHalt", id, seen(pending), "active")
	if effects := i.stops(); len(effects) != 1 || effects[0] != halt.Stop {
		t.Errorf("two people stop %v", effects)
	}
	agreed := i.expect(anna, "releaseHalt", id, consent(page), "active")
	i.expect(anna, "releaseHalt", id, consent(page), "k14.conflict.same_person")
	i.expect(bert, "releaseHalt", id, consent(page), "k14.conflict.halt_changed")
	i.expect(bert, "releaseHalt", id, consent(agreed), "observation")
	if effects := i.stops(); len(effects) != 1 || effects[0] != halt.ReadOnly {
		t.Errorf("the observation stops %v", effects)
	}

	whole := i.expect(anna, "getHalt", id, nil, "observation")
	set, err := jose.ParseSignatureSet(whole.Release.Statement)
	if err != nil {
		t.Fatal(err)
	}
	service := keys.NewService(i.kernel.Client("k01", keys.Provider(i.kernel.Vault.Address), nil),
		servicetest.Catalogue(t, "k01"))
	known, err := service.KeySet(servicetest.Run(t), release)
	if err != nil {
		t.Fatal(err)
	}
	statement, err := set.Verify(nil, jose.KeysOf(known, release))
	if err != nil || !bytes.Contains(statement, []byte(id)) {
		t.Errorf("statement %s, %v", statement, err)
	}
	var found []halts.Halt
	if code := i.ask(bert, "listHalts", "", nil, &found); code != "" || len(found) != 1 || found[0].ID != id {
		t.Errorf("list %+v, %s", found, code)
	}
	if code := i.ask(cleo, "listHalts", "", nil, nil); code != "k14.forbidden.denied" {
		t.Errorf("the list for whoever may do nothing: %q", code)
	}
	// K03 has written down why, so K14 only refers to that.
	if entries := i.kernel.Chain.Entries("system.refused"); len(entries) != 0 {
		t.Errorf("entries of K14 %+v", entries)
	}
}

// Halting works while K03 and K18 are away; a release waits for both.
func TestWithoutTheOthers(t *testing.T) {
	i := newInstallation(t, nil)
	first := i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active")
	i.kernel.Rules.Fail("halted.provider")
	second := i.expect(anna, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "active")
	i.expect(anna, "releaseHalt", first.ID, consent(first), "k14.halted.provider")
	i.expect(bert, "orderHalt", "", wish(halts.Tool, "file-gateway"), "k14.halted.provider")
	i.kernel.Rules.Fail("")
	i.expect(bert, "releaseHalt", first.ID, consent(first), "observation")
	i.expect(bert, "releaseHalt", first.ID, consent(first), "k14.conflict.halt_state")
	i.expect(bert, "getHalt", wire.NewID(), nil, "k14.invalid.not_found")

	i.kernel.Vault.Fail("halted.provider")
	i.expect(bert, "orderHalt", "", wish(halts.Tool, "file-gateway"), "active")
	i.expect(bert, "releaseHalt", second.ID, consent(second), "k14.halted.keys")
	i.kernel.Vault.Fail("")
	i.expect(bert, "releaseHalt", second.ID, consent(second), "observation")
}

// People learn what they may halt and release, and get their halts page by page.
func TestLooking(t *testing.T) {
	i := newInstallation(t, nil)
	var scopes orders.Scopes
	if code := i.ask(anna, "listHaltScopes", "", nil, &scopes); code != "" || !scopes.Decided ||
		!slices.Equal(scopes.Order, halts.Orderable) || !slices.Equal(scopes.Release, halts.Orderable) {
		t.Errorf("scopes %+v, %s", scopes, code)
	}
	if code := i.ask(cleo, "listHaltScopes", "", nil, nil); code != "k14.forbidden.denied" {
		t.Errorf("the scopes for whoever may do nothing: %q", code)
	}

	first := i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active").ID
	second := i.expect(anna, "orderHalt", "", wish(halts.Tool, "crm-gateway"), "active").ID
	page := func(before wire.ID) (found []halts.Halt) {
		t.Helper()
		query := url.Values{"before": {string(before)}, "state": {"active"}, "limit": {"1"}}
		_, err := i.people[anna].Call(i.signedIn(anna), "listHalts", client.Input{Query: query}, &found)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if older := page(second); len(older) != 1 || older[0].ID != first {
		t.Errorf("after the second halt: %+v", older)
	}
	if none := page(first); len(none) != 0 {
		t.Errorf("after the first halt: %+v", none)
	}
}
