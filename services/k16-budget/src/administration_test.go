// Tests of the administration as K01 offers it (K16 LLD 4, 4.1 and 5).

package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// shown is what K01 gets about a budget or a limit.
type shown struct {
	ID        wire.ID  `json:"id"`
	Subject   string   `json:"subject"`
	Cents     float64  `json:"amount_cents"`
	Maximum   int64    `json:"maximum"`
	Used      *float64 `json:"used_cents"`
	Reserved  *float64 `json:"reserved_cents"`
	Exhausted *bool    `json:"exhausted"`
}

// String writes what is shown in one line; what is missing is a dash.
func (s shown) String() string {
	line := fmt.Sprintf("%s %g", s.Subject, s.Cents)
	for _, amount := range []*float64{s.Used, s.Reserved} {
		if amount == nil {
			line += " -"
		} else {
			line += fmt.Sprintf(" %g", *amount)
		}
	}
	if s.Exhausted == nil {
		return line + " -"
	}
	return line + fmt.Sprintf(" %t", *s.Exhausted)
}

// administrator lets Cleo, and nobody else, manage and read the costs of the area default.
func (s *stage) administrator() *client.Client {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		managing := asked.Action == "cost.manage" || asked.Action == "cost.read"
		return asked.Subject == cleo && managing && asked.Resource.Type == "CostScope" && asked.Resource.ID == "default"
	})
	return s.client("k01", of(cleo))
}

// sends names a budget or a limit and has a body with a new key.
func sends(name, id string, body any) client.Input {
	input := client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
	if name != "" {
		input.Path = map[string]string{name: id}
	}
	return input
}

// definition is a budget as an administrator wants it.
func definition(scope, subject string, cents int) map[string]any {
	return map[string]any{
		"scope": scope, "subject": subject, "amount_cents": cents, "period": "month", "kind": "hard",
	}
}

// A budget counts from its creation to its deletion, and every change of it is proven once.
func TestTheLifeOfABudget(t *testing.T) {
	s := start(t)
	calls, gateway := s.administrator(), s.client("k10", of(anna))
	var made, again, changed shown
	wanted := sends("", "", definition("area", "default", 10))
	for _, answer := range []*shown{&made, &again} {
		if code := s.call(calls, "createBudget", wanted, answer); code != "" {
			t.Fatalf("create: %q", code)
		}
	}
	if made != again || made.Cents != 10 {
		t.Errorf("the budget %s, and for the repeated request %s", made, again)
	}
	second := sends("", "", definition("area", "default", 5))
	if code := s.call(calls, "createBudget", second, nil); code != "conflict.exists" {
		t.Errorf("a second budget: %q", code)
	}
	if code := s.call(gateway, "reserve", wants(11), nil); code != "forbidden.budget" {
		t.Errorf("a call that does not fit: %q", code)
	}
	id := string(made.ID)
	raised := sends("budget", id, map[string]any{"amount_cents": 20, "thresholds": []int{100, 50}})
	if code := s.call(calls, "changeBudget", raised, &changed); code != "" || changed.Cents != 20 {
		t.Errorf("change: %s, %q", changed, code)
	}
	if code := s.call(gateway, "reserve", wants(11), nil); code != "" {
		t.Errorf("after the change: %q", code)
	}
	gone := client.Input{Path: map[string]string{"budget": id}}
	for _, wanted := range []string{"", "invalid.not_found"} {
		if code := s.call(calls, "deleteBudget", gone, nil); code != wanted {
			t.Errorf("delete: %q instead of %q", code, wanted)
		}
	}
	entry := `{"amount_cents":%d,"budget":%q,"change":%q,"kind":"hard","period":"month","scope":"area"}`
	s.proves(cleo, "k16.budget", fmt.Sprintf(entry, 10, id, "created"), fmt.Sprintf(entry, 20, id, "changed"),
		fmt.Sprintf(entry, 20, id, "deleted"))
}

// An action is possible as soon as its limit is defined, and no longer than that.
func TestTheLifeOfALimit(t *testing.T) {
	s := start(t)
	calls, crossing := s.administrator(), s.client("k11", of(anna))
	mail := func() string {
		var answer judged
		request := client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}}
		request.Body = map[string]any{"quantities": map[string]int64{"mail.day": 1}}
		if code := s.call(crossing, "checkLimits", request, &answer); code != "" {
			t.Fatal(code)
		}
		return answer.Result
	}
	before := mail()
	var made, changed shown
	wanted := sends("", "", map[string]any{
		"area": "default", "name": "mail.day", "unit": "count", "maximum": 1, "period": "day",
		"key": []string{"principal"},
	})
	if code := s.call(calls, "createLimit", wanted, &made); code != "" {
		t.Fatalf("create: %q", code)
	}
	first, second := mail(), mail()
	raised := sends("limit", string(made.ID), map[string]any{"maximum": 2})
	if code := s.call(calls, "changeLimit", raised, &changed); code != "" || changed.Maximum != 2 {
		t.Errorf("change: %+v, %q", changed, code)
	}
	third := mail()
	var listed []shown
	if code := s.call(calls, "listLimits", client.Input{}, &listed); code != "" || len(listed) != 1 {
		t.Errorf("the list: %v, %q", listed, code)
	}
	gone := client.Input{Path: map[string]string{"limit": string(made.ID)}}
	if code := s.call(calls, "deleteLimit", gone, nil); code != "" {
		t.Errorf("delete: %q", code)
	}
	results := []string{before, first, second, third, mail()}
	if !slices.Equal(results, []string{"deny", "allow", "deny", "allow", "deny"}) {
		t.Errorf("the mails: %q", results)
	}
	entry := `{"change":%q,"limit":%q,"maximum":%d,"name":"mail.day","period":"day","unit":"count"}`
	s.proves(cleo, "k16.limit-definition", fmt.Sprintf(entry, "created", made.ID, 1),
		fmt.Sprintf(entry, "changed", made.ID, 2), fmt.Sprintf(entry, "deleted", made.ID, 2))
}

// Everybody sees their own part, the administrator the sums, and nobody what single people used.
func TestWhoSeesWhat(t *testing.T) {
	s := start(t)
	calls := s.administrator()
	s.budget("area", "default", 100)
	s.budget("group", "g-field", 100)
	s.budget("user", "group:g-field", 10)
	for person, cents := range map[wire.Pseudonym]float64{anna: 4, ben: 7} {
		gateway := s.client("k10", of(person))
		made := s.reserves(gateway, wants(cents))
		if code := s.call(gateway, "commit", about(made.ID, map[string]any{"amount_cents": cents}), nil); code != "" {
			t.Fatal(code)
		}
	}
	s.reserves(s.client("k10", of(anna)), wants(2))
	mine := client.Input{Query: map[string][]string{"mine": {"true"}}}
	var all, own []shown
	if code := s.call(calls, "listBudgets", client.Input{}, &all); code != "" ||
		fmt.Sprint(all) != "[default 100 11 2 false g-field 100 - - false group:g-field 10 - - -]" {
		t.Errorf("the administrator sees %v, %q", all, code)
	}
	if code := s.call(s.client("k01", of(anna)), "listBudgets", mine, &own); code != "" ||
		fmt.Sprint(own) != "[default 100 4 2 false g-field 100 4 2 false group:g-field 10 4 2 false]" {
		t.Errorf("Anna sees %v, %q", own, code)
	}
	s.Rules.Fail("halted.provider")
	if code := s.call(s.client("k01", of(anna)), "listBudgets", mine, nil); code != "" {
		t.Errorf("one's own budgets without K03: %q", code)
	}
}

// Only K03 lets somebody read or change budgets and limits, and only for the area of the token.
// Without K03 or K13 nothing changes.
func TestWhatNobodyMayDo(t *testing.T) {
	s := start(t)
	calls := s.administrator()
	elsewhere := definition("area", "works", 5)
	elsewhere["area"] = "works"
	budget := sends("", "", definition("area", "default", 5))
	limit := sends("", "", map[string]any{
		"area": "default", "name": "mail.day", "unit": "count", "maximum": 1, "period": "day", "key": []string{},
	})
	named := client.Input{Path: map[string]string{"budget": string(wire.NewID()), "limit": string(wire.NewID())}}
	amount, maximum := named, named
	amount.Header, amount.Body = budget.Header, map[string]any{"kind": "soft"}
	maximum.Header, maximum.Body = budget.Header, map[string]any{"maximum": 1}
	for operation, input := range map[string]client.Input{
		"listBudgets": {}, "createBudget": budget, "changeBudget": amount, "deleteBudget": named,
		"listLimits": {}, "createLimit": limit, "changeLimit": maximum, "deleteLimit": named,
		"usageReport": january(url.Values{"by": {"area"}}),
	} {
		if code := s.call(s.client("k01", of(anna)), operation, input, nil); code != "forbidden.denied" {
			t.Errorf("%s without the right: %q", operation, code)
		}
	}
	if code := s.call(calls, "createBudget", sends("", "", elsewhere), nil); code != "forbidden.denied" {
		t.Errorf("a budget of another area: %q", code)
	}
	wrong := sends("", "", definition("agent", "offers", 5))
	if code := s.call(calls, "createBudget", wrong, nil); code != "invalid.request" {
		t.Errorf("a budget in which nothing counts: %q", code)
	}
	s.Rules.Fail("halted.provider")
	if code := s.call(calls, "createBudget", budget, nil); code != "halted.provider" {
		t.Errorf("without K03: %q", code)
	}
	s.Rules.Fail("")
	s.Chain.Fail("halted.provider")
	for operation, input := range map[string]client.Input{"createBudget": budget, "createLimit": limit} {
		if code := s.call(calls, operation, input, nil); code != "halted.evidence" {
			t.Errorf("%s without K13: %q", operation, code)
		}
	}
	if kept := s.count("SELECT (SELECT count(*) FROM budget) + (SELECT count(*) FROM action_limit)"); kept != 0 {
		t.Errorf("%d budgets and limits are there all the same", kept)
	}
}
