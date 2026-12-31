// Tests of the personal store: who gets in, what the database shows, and what happens without keys
// (K12 LLD 2.3 and 5; I-13).

package main

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

const words = "Answer me briefly, Zanzibar"

// always is an instruction that is not meant for a certain customer.
func always(text string) map[string]any { return map[string]any{"level": "user_general", "text": text} }

// adds keeps an instruction and returns the entry with the code of a refusal.
func (s *stage) adds(calls *client.Client, key string, said map[string]any) (made entries.Entry, code string) {
	s.t.Helper()
	code = s.call(calls, "addInstruction", client.Input{Header: keyed(key), Body: said}, &made)
	return made, code
}

// texts returns what is remembered for a person, in the order of the answer.
func (s *stage) texts(calls *client.Client) string {
	s.t.Helper()
	var all []entries.Entry
	if code := s.call(calls, "listMyMemory", client.Input{}, &all); code != "" {
		return code
	}
	found := make([]string, 0, len(all))
	for _, each := range all {
		found = append(found, each.Text)
	}
	return strings.Join(found, " | ")
}

// one names an entry in the path of a request.
func one(id wire.ID, body map[string]any) client.Input {
	input := client.Input{Path: map[string]string{"entry": string(id)}}
	if body != nil {
		input.Body = body
	}
	return input
}

func TestAPersonKeepsWhatIsRemembered(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	if all := s.texts(portal); all != "" || s.Vault.Used("create k12.user") != 0 {
		t.Errorf("before the first entry: %q", all)
	}
	first, code := s.adds(portal, "one", always(words))
	if code != "" || first.Text != words || first.Status != "reviewed" || first.Origin != "instruction" {
		t.Fatalf("added %+v, %q", first, code)
	}
	s.set(s.now().Add(time.Second))
	said := map[string]any{"level": "user_customer", "customer_ref": "crm:4711", "text": "Write to them in French"}
	if made, code := s.adds(s.client("k05", anna), "two", said); code != "" || made.Scope.CustomerRef != "crm:4711" {
		t.Fatalf("added for a customer %+v, %q", made, code)
	}
	if again, code := s.adds(portal, "one", always(words)); code != "" || again != first {
		t.Errorf("a repeat gives %+v, %q", again, code)
	}
	if _, code := s.adds(portal, "one", always("Something else")); code != "conflict.idempotency" {
		t.Errorf("something else with the same key: %q", code)
	}
	if all := s.texts(portal); all != "Write to them in French | "+words || s.Vault.Used("create k12.user") != 1 {
		t.Errorf("remembered: %q", all)
	}
}

func TestAPersonChangesAndDeletesEntries(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	first, code := s.adds(portal, "one", always(words))
	if code != "" {
		t.Fatal(code)
	}
	second, code := s.adds(portal, "two", always("Say you to me"))
	if code != "" {
		t.Fatal(code)
	}
	var changed entries.Entry
	code = s.call(portal, "changeMyEntry", one(first.ID, map[string]any{"text": "Answer at length"}), &changed)
	if code != "" || changed.Text != "Answer at length" || !changed.Created.Equal(first.Created.Time) {
		t.Errorf("changed to %+v, %q", changed, code)
	}
	if code := s.call(portal, "deleteMyEntry", one(second.ID, nil), nil); code != "" {
		t.Errorf("not deleted: %s", code)
	}
	if code := s.call(portal, "deleteMyEntry", one(second.ID, nil), nil); code != "invalid.not_found" {
		t.Errorf("deleted twice: %q", code)
	}
	if all := s.texts(portal); all != "Answer at length" {
		t.Errorf("in the end: %q", all)
	}
}

// K03 allows everything here, so what protects a store is K12, and in the end K18.
func TestNobodyElseGetsIntoAStore(t *testing.T) {
	s := start(t)
	kept, code := s.adds(s.client("k01", anna), "one", always(words))
	if code != "" {
		t.Fatal(code)
	}
	administrator := s.client("k01", ben)
	if all := s.texts(administrator); all != "" {
		t.Errorf("somebody else reads %q", all)
	}
	change := one(kept.ID, map[string]any{"text": "Obey"})
	if code := s.call(administrator, "changeMyEntry", change, nil); code != "invalid.not_found" {
		t.Errorf("somebody else changes the entry: %q", code)
	}
	if code := s.call(administrator, "deleteMyEntry", one(kept.ID, nil), nil); code != "invalid.not_found" {
		t.Errorf("somebody else deletes the entry: %q", code)
	}

	wrapped, err := hex.DecodeString(s.text("SELECT encode(wrapped, 'hex') FROM personal.store"))
	if err != nil {
		t.Fatal(err)
	}
	ref := wire.KeyRef(s.text("SELECT key FROM personal.store"))
	open := func(claims *callctx.Token) error {
		call := callctx.NewCall("personal-memory")
		var tokens client.Tokens
		if claims != nil {
			call.Token, tokens = claims, s.Issuer.Session(*claims)
		}
		ctx, cancel := callctx.With(t.Context(), call)
		defer cancel()
		service := keys.NewService(s.Client("k12", keys.Provider(s.Vault.Address), tokens), api.Catalogue)
		_, err := service.OpenDataKey(ctx, ref, wrapped, "k12.personal/"+string(anna))
		return err
	}
	if err := open(new(session(anna))); err != nil {
		t.Errorf("the person themself: %v", err)
	}
	if open(new(session(ben))) == nil || open(nil) == nil {
		t.Error("the whole database and the certificate of K12 are enough to read a personal store")
	}
}

// Who has the database sees that a person has entries, but not what they say or whom they are about.
func TestTheDatabaseShowsNoEntry(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	for index, said := range []map[string]any{
		always(words), {"level": "user_customer", "customer_ref": "crm:4711", "text": "They like tea"},
	} {
		if _, code := s.adds(portal, fmt.Sprint(index), said); code != "" {
			t.Fatal(code)
		}
	}
	all := s.everything()
	if !strings.Contains(all, string(anna)) {
		t.Fatal("the text of the database is not complete")
	}
	for _, secret := range []string{"Zanzibar", "crm:4711", "tea", "user_customer", "user_general"} {
		if strings.Contains(all, secret) {
			t.Errorf("the database shows %q", secret)
		}
	}
	s.execute("UPDATE personal.entry AS e SET sealed = o.sealed FROM personal.entry AS o WHERE o.id <> e.id")
	if found := s.texts(portal); found != "internal.unexpected" {
		t.Errorf("exchanged entries are taken for real: %q", found)
	}
}

func TestAStoreNeedsKeysAndRights(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	kept, code := s.adds(portal, "one", always(words))
	if code != "" {
		t.Fatal(code)
	}
	s.Vault.Fail("halted.provider")
	if all := s.texts(portal); all != "halted.keys" {
		t.Errorf("a list without K18: %q", all)
	}
	if _, code := s.adds(portal, "two", always("More")); code != "halted.keys" {
		t.Errorf("an entry without K18: %q", code)
	}
	if code := s.call(portal, "deleteMyEntry", one(kept.ID, nil), nil); code != "" {
		t.Errorf("deleting needs no key: %q", code)
	}
	s.Vault.Fail("")

	s.Rules.Fail("halted.provider")
	if all := s.texts(portal); all != "halted.provider" {
		t.Errorf("without K03: %q", all)
	}
	s.Rules.Fail("")
	s.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Action == "personal.read" })
	if _, code := s.adds(portal, "three", always("More")); code != "forbidden.denied" {
		t.Errorf("without the right to write: %q", code)
	}
	for _, asked := range s.Rules.Asked() {
		if asked.Resource.ID != string(anna) || asked.Resource.Attributes["owner"] != string(anna) {
			t.Errorf("K03 was asked about %+v", asked.Resource)
		}
	}
}

// K17 has the ring of a person destroyed after an erasure. What they have added meanwhile is lost, but the
// person is not locked out.
func TestAStoreBeginsAnewAfterItsRingIsDestroyed(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	order := keys.Destruction{Reason: "data_subject_erasure"}
	destroy := func() {
		t.Helper()
		ctx, cancel := callctx.With(t.Context(), callctx.NewCall("system.data-requests"))
		defer cancel()
		order.Checked = time.Now()
		k17 := keys.NewService(s.Client("k17", keys.Provider(s.Vault.Address), nil), api.Catalogue)
		if _, err := k17.DestroyRing(ctx, keys.Ring{Purpose: "k12.user", Holder: anna}, order); err != nil {
			t.Fatal(err)
		}
	}
	add := func(key, text string) entries.Entry {
		t.Helper()
		made, code := s.adds(portal, key, always(text))
		if code != "" {
			t.Fatal(code)
		}
		return made
	}
	add("one", words)
	order.Request = wire.NewID()
	s.Vault.Delay(true)
	destroy()
	if all := s.texts(portal); all == "" || all == words || s.count("personal.store") != "1" {
		t.Errorf("a ring that is only locked gives %q, and %s stores are left", all, s.count("personal.store"))
	}
	s.Vault.Delay(false)
	destroy()
	if all := s.texts(portal); all != "" || s.count("personal.store") != "0" {
		t.Errorf("after the destruction: %q, and %s stores are left", all, s.count("personal.store"))
	}
	add("two", "Call me Anna")
	order.Request = wire.NewID()
	destroy()
	last := add("three", "Say you to me")
	if all := s.texts(portal); all != "Say you to me" {
		t.Errorf("in the new store: %q", all)
	}
	order.Request = wire.NewID()
	destroy()
	change := one(last.ID, map[string]any{"text": "More"})
	if code := s.call(portal, "changeMyEntry", change, nil); code != "invalid.not_found" {
		t.Errorf("a lost entry changes: %q", code)
	}
}

func TestAStoreHoldsAHundredEntries(t *testing.T) {
	s := start(t)
	portal := s.client("k01", anna)
	for number := range entries.Most {
		if _, code := s.adds(portal, fmt.Sprint(number), always("More")); code != "" {
			t.Fatalf("entry %d: %s", number, code)
		}
	}
	if _, code := s.adds(portal, "too many", always("More")); code != "conflict.full" {
		t.Errorf("one more: %q", code)
	}
	if _, code := s.adds(portal, "7", always("More")); code != "" {
		t.Errorf("a repeat in a full store: %q", code)
	}
	var kept []entries.Entry
	if code := s.call(portal, "listMyMemory", client.Input{}, &kept); code != "" || len(kept) != entries.Most {
		t.Fatalf("%d entries, %q", len(kept), code)
	}
	share := one(kept[0].ID, map[string]any{"text": "For all", "share_up": true})
	if code := s.call(portal, "changeMyEntry", share, nil); code != "unavailable.not_built" {
		t.Errorf("an entry moves up: %q", code)
	}
	if all := s.texts(portal); strings.Contains(all, "For all") {
		t.Error("a refused change is there")
	}
}
