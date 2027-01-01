// Tests of recalling as K05 does it before an answer (K12 LLD 3.2 and 5).

package main

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

// recalls asks what is remembered at some levels and returns the answer as a text.
func (s *stage) recalls(calls *client.Client, customer string, levels ...string) string {
	s.t.Helper()
	question := map[string]any{"task": "answer", "levels": levels}
	if customer != "" {
		question["customer_ref"] = customer
	}
	var got entries.Recall
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("personal-memory"))
	defer end()
	if code := s.callIn(ctx, calls, "recall", client.Input{Body: question}, &got); code != "" {
		return code
	}
	said := []string{got.Completeness}
	for _, each := range got.Missing {
		said = append(said, "no "+each.Level+" ("+each.Code+")")
	}
	for _, each := range got.Entries {
		said = append(said, each.Text)
	}
	return strings.Join(said, ", ")
}

// remembers keeps one entry that is always meant and one for a customer.
func (s *stage) remembers() {
	s.t.Helper()
	portal := s.client("k01", anna)
	customer := map[string]any{"level": "user_customer", "customer_ref": "crm:4711", "text": "in French"}
	for key, said := range map[string]map[string]any{"one": always("briefly"), "two": customer} {
		if _, code := s.adds(portal, key, said); code != "" {
			s.t.Fatal(code)
		}
	}
}

func TestARecallKnowsWhatAppliesToTheRun(t *testing.T) {
	s := start(t)
	assistant := s.client("k05", anna)
	if got := s.recalls(assistant, "", "user_general"); got != "complete" {
		t.Errorf("before the first entry: %s", got)
	}
	s.remembers()
	if got := s.recalls(assistant, "crm:4711", "user_general", "user_customer"); got != "complete, in French, briefly" {
		t.Errorf("for the customer: %s", got)
	}
	if got := s.recalls(assistant, "", "user_general", "user_customer"); got != "complete, briefly" {
		t.Errorf("without a customer: %s", got)
	}
	wanted := "partial, no team (k12.unavailable.not_built), briefly"
	if got := s.recalls(assistant, "", "team", "user_general"); got != wanted {
		t.Errorf("with a level that is not built: %s", got)
	}
	if got := s.recalls(s.client("k05", ben), "crm:4711", "user_general", "user_customer"); got != "complete" {
		t.Errorf("for somebody else: %s", got)
	}
}

// A store that stays closed never looks like one without entries.
func TestAClosedStoreIsNotAnEmptyOne(t *testing.T) {
	s := start(t)
	s.remembers()
	assistant := s.client("k05", anna)
	s.Vault.Fail("halted.provider")
	wanted := "unavailable, no user_general (k12.halted.keys), no user_customer (k12.halted.keys)"
	if got := s.recalls(assistant, "crm:4711", "user_general", "user_customer"); got != wanted {
		t.Errorf("without K18: %s", got)
	}
	if got := s.recalls(s.client("k05", ben), "", "user_general"); got != "complete" {
		t.Errorf("for somebody who has no store: %s", got)
	}
	s.Vault.Fail("")
	if got := s.recalls(assistant, "", "user_general"); got != "complete, briefly" {
		t.Errorf("K18 is back: %s", got)
	}
}

func TestARecallNeedsTheRight(t *testing.T) {
	s := start(t)
	s.remembers()
	s.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Acting != helper })
	if got := s.recalls(s.client("k06", anna, helper), "", "user_general"); got != "forbidden.denied" {
		t.Errorf("an agent without the right: %s", got)
	}
	s.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Acting == helper && asked.Action == "personal.read" })
	if got := s.recalls(s.client("k06", anna, helper), "", "user_general"); got != "complete, briefly" {
		t.Errorf("an agent with the right: %s", got)
	}
	s.Rules.Fail("halted.provider")
	if got := s.recalls(s.client("k05", anna), "", "user_general"); got != "halted.provider" {
		t.Errorf("without K03: %s", got)
	}
}
