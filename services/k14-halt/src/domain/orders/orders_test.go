package orders

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// A person halts what K03 allows, and a repeat finds the same halt.
func TestOrder(t *testing.T) {
	f := newFixture(t)
	ctx, call := f.call(anna)
	order := wish(halts.Tool, "mail-gateway")
	halt, err := f.Order(ctx, call, order)
	if err != nil || halt.State != halts.Active || !slices.Equal(halt.Authors, []wire.Pseudonym{anna}) {
		t.Fatalf("halt %+v, %v", halt, err)
	}
	if want := (Question{ToOrder, Subject{halts.Tool, "mail-gateway"}, false}); f.rules.asked[0] != want {
		t.Errorf("K03 was asked %+v", f.rules.asked[0])
	}
	entry := f.ledger.last()
	if entry.Principal != anna || entry.Origin.Run != call.Run || entry.Origin.Purpose != call.Purpose ||
		entry.Halt.Authority != halts.ByDecision || entry.Halt.Decision != f.rules.last {
		t.Errorf("entry %+v, %+v", entry, entry.Halt)
	}
	if again, err := f.Order(ctx, call, order); err != nil || again.ID != halt.ID {
		t.Errorf("the repeat made %+v, %v", again, err)
	}
	order.Target = "crm-gateway"
	_, err = f.Order(ctx, call, order)
	f.fails("the same key for another order", err, halts.KeyReused)
}

// Only where K19 belongs to the installation are there action tokens to revoke.
func TestFollowUps(t *testing.T) {
	f := newFixture(t)
	if halt := f.halted(anna, halts.Tool, "mail-gateway"); len(halt.FollowUps) != 0 {
		t.Errorf("follow-ups without K19 %+v", halt.FollowUps)
	}
	f.Revoke = true
	halt := f.halted(anna, halts.Tool, "crm-gateway")
	if len(halt.FollowUps) != 1 || halt.FollowUps[0].Component != "k19" {
		t.Errorf("follow-ups with K19 %+v", halt.FollowUps)
	}
}

// Whoever may not order gets no halt, and K03 is asked only about people.
func TestRefusedOrders(t *testing.T) {
	f := newFixture(t)
	f.allow(func(wire.Pseudonym, Question) bool { return false })
	person := callctx.Token{Subject: anna, Area: "sales"}
	byAgent, account := person, person
	byAgent.Actor = &callctx.Actor{Subject: "s-k01", Actor: &callctx.Actor{Subject: agent}}
	account.Subject = "sa-" + anna[2:]
	cases := map[string]struct {
		caller string
		token  *callctx.Token
		scope  halts.Scope
	}{
		"agent for a person": {"k01", &byAgent, halts.Tool},
		"service account":    {"k01", &account, halts.Tool},
		"nobody":             {"k01", nil, halts.Tool},
		"rule for an area":   {"k21", nil, halts.Area},
	}
	for name, example := range cases {
		call := callctx.NewCall("operations")
		call.Caller, call.Token = example.caller, example.token
		ctx, call := f.with(call)
		_, err := f.Order(ctx, call, wish(example.scope, "sales"))
		f.refused(name, err, false)
	}
	if len(f.rules.asked) != 0 {
		t.Errorf("K03 was asked %+v", f.rules.asked)
	}
	ctx, call := f.call(anna)
	_, err := f.Order(ctx, call, wish(halts.Tool, "mail-gateway"))
	f.refused("denied by K03", err, true)
	if found := f.ledger.book.Halts("", 10); len(found) != 0 {
		t.Errorf("halts %+v", found)
	}
}

// K21 halts agents, tools and action types by its rules, without K03 and without a person.
func TestRule(t *testing.T) {
	f := newFixture(t)
	f.rules.fault = errAway
	for scope, target := range map[halts.Scope]string{
		halts.Agent: string(agent), halts.Tool: "mail-gateway", halts.ActionType: "offer.send",
	} {
		call := callctx.NewCall("system.incident")
		call.Caller = "k21"
		ctx, call := f.with(call)
		halt, err := f.Order(ctx, call, wish(scope, target))
		if err != nil || halt.State != halts.Active || !slices.Equal(halt.Authors, []wire.Pseudonym{halts.Rule}) {
			t.Errorf("%s: %+v, %v", scope, halt, err)
		}
		if authority := f.ledger.last().Halt.Authority; authority != halts.ByRule {
			t.Errorf("%s: allowed by %s", scope, authority)
		}
	}
}

// While K03 is away, people halt what it has allowed them before, and nothing else.
func TestRememberedRole(t *testing.T) {
	f := newFixture(t)
	f.halted(anna, halts.Tool, "mail-gateway")
	f.halted(anna, halts.Area, "public")
	f.halted(anna, halts.Agent, string(agent))
	allowed := f.rules.last
	f.halted(bert, halts.Area, "sales")
	order := func(person wire.Pseudonym, scope halts.Scope, target string) error {
		t.Helper()
		ctx, call := f.call(person)
		_, err := f.Order(ctx, call, wish(scope, target))
		return err
	}
	f.rules.fault = errAway
	if err := order(anna, halts.Agent, string(agent)); err != nil {
		t.Errorf("a remembered role: %v", err)
	}
	if entry := f.ledger.last().Halt; entry.Authority != halts.ByRole || entry.Decision != allowed {
		t.Errorf("entry %+v", entry)
	}
	f.fails("another scope", order(anna, halts.Task, string(wire.NewID())), errAway)
	f.fails("another person", order(cleo, halts.Tool, "mail-gateway"), errAway)
	f.fails("another area than the person's own", order(bert, halts.Area, "public"), errAway)
	f.fails("a role for the own area", order(anna, halts.Area, "sales"), errAway)
	if err := order(bert, halts.Area, "sales"); err != nil {
		t.Errorf("the own area: %v", err)
	}
	f.rules.fault = &Refused{Cause: errors.New("the person is blocked")}
	f.refused("a refusal is no missing decision", order(anna, halts.Tool, "mail-gateway"), false)

	f.rules.fault = nil
	f.allow(func(wire.Pseudonym, Question) bool { return false })
	f.refused("denied by K03", order(anna, halts.Tool, "mail-gateway"), true)
	f.rules.fault = errAway
	f.fails("a role that K03 has denied since", order(anna, halts.Tool, "mail-gateway"), errAway)
}

// The installation needs a second person, who has the same role.
func TestConfirm(t *testing.T) {
	f := newFixture(t)
	pending := f.halted(anna, halts.Installation, "")
	confirm := func(person wire.Pseudonym, id wire.ID) (halts.Halt, error) {
		ctx, call := f.call(person)
		return f.Confirm(ctx, call, id, pending.Revision)
	}
	_, err := confirm(anna, pending.ID)
	f.fails("the same person", err, halts.SamePerson)
	_, err = confirm(bert, wire.NewID())
	f.fails("a halt that nobody ordered", err, halts.Unknown)
	f.allow(func(person wire.Pseudonym, _ Question) bool { return person == bert })
	_, err = confirm(cleo, pending.ID)
	f.refused("a person without the role", err, true)

	halt, err := confirm(bert, pending.ID)
	if err != nil || halt.State != halts.Active || !slices.Equal(halt.Authors, []wire.Pseudonym{anna, bert}) {
		t.Errorf("halt %+v, %v", halt, err)
	}
	want := Question{ToOrder, Subject{halts.Installation, ""}, true}
	if asked := f.rules.asked[len(f.rules.asked)-1]; asked != want {
		t.Errorf("K03 was asked %+v", asked)
	}
}

// Without a majority nobody gets an answer that could be wrong.
func TestNoMajority(t *testing.T) {
	f := newFixture(t)
	id := f.halted(anna, halts.Tool, "mail-gateway").ID
	f.ledger.alone = true
	ctx, call := f.call(anna)
	_, err := f.Order(ctx, call, wish(halts.Tool, "mail-gateway"))
	f.fails("order", err, halts.ErrNoMajority)
	_, err = f.Confirm(ctx, call, id, 1)
	f.fails("confirm", err, halts.ErrNoMajority)
	_, err = f.Release(ctx, call, id, Consent{Justification: "the offers are corrected"})
	f.fails("release", err, halts.ErrNoMajority)
	_, err = f.Get(ctx, call, id)
	f.fails("get", err, halts.ErrNoMajority)
	_, err = f.List(ctx, call, Page{Limit: 10})
	f.fails("list", err, halts.ErrNoMajority)
}
