// Tests of run records and feedback as K05 and K09 send them (K12 LLD 3.1, 4 and 5).

package main

import (
	"encoding/json/v2"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// proof is the answer to a record or a feedback.
type proof struct {
	Evidence wire.EvidenceRef `json:"evidence"`
}

// answered is what the assistant has seen of a question that it answered with one passage.
func answered() map[string]any {
	return map[string]any{"task": "answer", "route": "api", "parts": []map[string]any{
		{
			"origin": "content_read", "kind": "passage", "ref": wire.NewID(), "object": wire.NewID(),
			"source": "graph",
		},
		{"origin": "agent_action", "kind": "outcome", "code": "answered"},
	}}
}

// records sends what a component has seen of a run of its own, and returns the run, the entry in the
// evidence chain, and the code of a refusal.
func (s *stage) records(calls *client.Client, key string, seen map[string]any) (wire.ID, proof, string) {
	s.t.Helper()
	ctx := servicetest.Run(s.t)
	call, _ := callctx.From(ctx)
	body := maps.Clone(seen)
	body["run"] = call.Run
	var got proof
	code := s.callIn(ctx, calls, "recordRun", client.Input{Header: keyed(key), Body: body}, &got)
	return call.Run, got, code
}

// rates sends what a person says about a run.
func (s *stage) rates(calls *client.Client, run wire.ID, key string, said map[string]any) (proof, string) {
	s.t.Helper()
	var got proof
	code := s.call(calls, "addFeedback", client.Input{
		Path: map[string]string{"run": string(run)}, Header: keyed(key), Body: said,
	}, &got)
	return got, code
}

// fields returns the only entry of a type in the evidence chain as a text.
func (s *stage) fields(kind string) string {
	s.t.Helper()
	text, err := json.Marshal(s.Chain.Only(s.t, kind).Fields, json.Deterministic(true))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(text)
}

func TestARunIsProvenAndKeptOnce(t *testing.T) {
	s := start(t)
	assistant, seen := s.client("k05", anna, helper), answered()
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	seen["run"] = call.Run
	var first, second proof
	input := client.Input{Header: keyed("one"), Body: seen}
	for _, got := range []*proof{&first, &second} {
		if code := s.callIn(ctx, assistant, "recordRun", input, got); code != "" {
			t.Fatalf("refused: %s", code)
		}
	}
	if first != second || s.text("SELECT count(*)::text FROM record") != "1" {
		t.Errorf("a repeat has the entry %v instead of %v, or a record of its own", second, first)
	}
	wanted := `{"outcome":"answered","parts":2,"signal_parts":1,"task":"answer"}`
	if fields := s.fields("l.recorded"); fields != wanted {
		t.Errorf("proven: %s", fields)
	}
	if entry := s.Chain.Only(t, "l.recorded"); entry.Principal != anna || entry.Run != call.Run {
		t.Errorf("proven for %s in %s", entry.Principal, entry.Run)
	}

	seen["task"] = "summarise"
	if code := s.callIn(ctx, assistant, "recordRun", input, nil); code != "conflict.idempotency" {
		t.Errorf("another content with the same key: %q", code)
	}
	if _, _, code := s.records(s.client("k05", ben), "one", answered()); code != "conflict.idempotency" {
		t.Errorf("another person with the same key: %q", code)
	}
	if _, _, code := s.records(s.client("k09", ben), "one", map[string]any{
		"task": "answer", "parts": []map[string]any{{"origin": "tool_response", "kind": "tool_call"}},
	}); code != "" {
		t.Errorf("another component with a key of its own: %q", code)
	}
}

// Who has the database learns neither who asked nor what anybody said.
func TestTheDatabaseNamesNobody(t *testing.T) {
	s := start(t)
	assistant := s.client("k05", anna)
	run, _, code := s.records(assistant, "one", answered())
	if code != "" {
		t.Fatal(code)
	}
	const words = "The holiday starts in July"
	said := map[string]any{"class": "wrong", "correction": words, "answer": wire.NewID()}
	if _, code := s.rates(assistant, run, "two", said); code != "" {
		t.Fatal(code)
	}
	all := s.everything()
	if !strings.Contains(all, string(run)) {
		t.Fatal("the text of the database is not complete")
	}
	for _, secret := range []string{string(anna), strings.TrimPrefix(string(anna), "p-"), words} {
		if strings.Contains(all, secret) {
			t.Errorf("the database shows %q", secret)
		}
	}
	if fields := s.fields("l.feedback"); fields != `{"answer":"`+string(said["answer"].(wire.ID))+`","class":"wrong"}` {
		t.Errorf("proven: %s", fields)
	}
	next := s.now().AddDate(1, 0, 0)
	s.set(next)
	if _, _, code := s.records(assistant, "three", answered()); code != "" {
		t.Fatal(code)
	}
	if hashes := s.text("SELECT count(DISTINCT hash)::text FROM holder"); hashes != "2" {
		t.Errorf("a person has %s hashes in two years", hashes)
	}
}

// Content that was read cannot be turned into something to learn from (I-10).
func TestContentNeverBecomesASignal(t *testing.T) {
	s := start(t)
	for index, each := range []struct {
		sender, origin, kind string
		more                 map[string]any
		code                 string
	}{
		{"k09", "agent_action", "step", nil, "forbidden.origin"},
		{"k05", "tool_response", "tool_call", nil, "forbidden.origin"},
		{"k05", "user_feedback", "correction", nil, "forbidden.origin"},
		{"k10", "target_reconciliation", "step", nil, "forbidden.origin"},
		{"k05", "agent_action", "passage", map[string]any{"object": wire.NewID()}, "invalid.request"},
		{"k05", "content_read", "passage", nil, "invalid.request"},
		{"k05", "content_read", "outcome", map[string]any{"code": "answered"}, "invalid.request"},
	} {
		part := map[string]any{"origin": each.origin, "kind": each.kind}
		maps.Copy(part, each.more)
		sent := map[string]any{"task": "answer", "parts": []map[string]any{part}}
		if _, _, code := s.records(s.client(each.sender, anna), strconv.Itoa(index), sent); code != each.code {
			t.Errorf("%s sends %s of kind %s: %q instead of %q", each.sender, each.origin, each.kind, code, each.code)
		}
	}
	if kept := s.text("SELECT count(*)::text FROM record"); kept != "0" || len(s.Chain.Entries("l.recorded")) > 0 {
		t.Errorf("%s records are kept", kept)
	}
}

func TestOnlyThePersonRatesTheirRun(t *testing.T) {
	s := start(t)
	assistant := s.client("k05", anna)
	run, _, code := s.records(assistant, "one", answered())
	if code != "" {
		t.Fatal(code)
	}
	said := map[string]any{"class": "helpful"}
	for name, stranger := range map[string]*client.Client{
		"somebody else": s.client("k05", ben), "an agent of the person": s.client("k05", anna, helper),
	} {
		if _, code := s.rates(stranger, run, "two", said); code != "invalid.not_found" {
			t.Errorf("%s: %q", name, code)
		}
	}
	if _, code := s.rates(assistant, wire.NewID(), "two", said); code != "invalid.not_found" {
		t.Errorf("a run that nobody has recorded: %q", code)
	}
	first, code := s.rates(assistant, run, "two", said)
	if code != "" {
		t.Fatalf("the person themself: %s", code)
	}
	if again, code := s.rates(assistant, run, "two", said); code != "" || again != first {
		t.Errorf("a repeat has the entry %v, %q", again, code)
	}
	if _, code := s.rates(assistant, run, "two", map[string]any{"class": "wrong"}); code != "conflict.idempotency" {
		t.Errorf("something else with the same key: %q", code)
	}
	if _, code := s.rates(assistant, run, "three", map[string]any{"class": "outdated"}); code != "" {
		t.Errorf("a second thought: %s", code)
	}
	if class := s.text("SELECT string_agg(class, ',') FROM feedback WHERE latest"); class != "outdated" {
		t.Errorf("what counts is %q", class)
	}
}

// The person sends their feedback again in a new call, after the database has failed behind its proof.
func TestAFeedbackIsProvenOnceAndRepeated(t *testing.T) {
	s := start(t)
	assistant, said := s.client("k05", anna), map[string]any{"class": "helpful"}
	run, _, code := s.records(assistant, "one", answered())
	if code != "" {
		t.Fatal(code)
	}
	mend := s.breaks("feedback")
	if _, code := s.rates(assistant, run, "two", said); code == "" || len(s.Chain.Entries("l.feedback")) != 1 {
		t.Errorf("without the database: %q, proven is %v", code, s.Chain.Entries("l.feedback"))
	}
	mend()
	if _, code := s.rates(assistant, run, "two", said); code != "" {
		t.Errorf("the repeat: %q", code)
	}
	if proof := s.Chain.Only(t, "l.feedback"); proof.Run != run {
		t.Errorf("the feedback about the run %s is proven in %s", run, proof.Run)
	}
}

// What cannot be proven or sealed is not kept, and the caller hears why.
func TestRecordingHaltsInsteadOfGuessing(t *testing.T) {
	s := start(t)
	assistant := s.client("k05", anna)
	s.Vault.Fail("halted.provider")
	if _, _, code := s.records(assistant, "one", answered()); code != "halted.keys" {
		t.Errorf("the first record of an area without K18: %q", code)
	}
	s.Vault.Fail("")
	if _, _, code := s.records(assistant, "one", answered()); code != "" {
		t.Errorf("K18 is back: %q", code)
	}
	s.Vault.Fail("halted.provider")
	if _, _, code := s.records(assistant, "two", answered()); code != "" {
		t.Errorf("a known person without K18: %q", code)
	}
	s.Chain.Fail("halted.provider")
	run, _, code := s.records(assistant, "three", answered())
	if code != "halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	if _, code := s.rates(assistant, run, "four", map[string]any{"class": "wrong"}); code != "invalid.not_found" {
		t.Errorf("a record that could not be proven is there: %q", code)
	}
	s.Chain.Fail("")
	storetest.Outage(t, func() {
		if _, _, code := s.records(assistant, "five", answered()); code != "unavailable.provider" {
			t.Errorf("without the database: %q", code)
		}
	})
	s.wait("the unit finds the database again", func() bool {
		_, _, code := s.records(assistant, "six", answered())
		return code != "unavailable.provider"
	})
	s.wait("the test finds it, too", func() bool {
		return s.database.Read(t.Context(), func(pgx.Tx) error { return nil }) == nil
	})
	if kept := s.text("SELECT string_agg(request, ' ' ORDER BY request) FROM record"); kept != "one six two" {
		t.Errorf("kept: %s", kept)
	}
}

// Records of a person who is not known yet can arrive at the same time, also at several instances.
func TestFirstRecordsAtTheSameTime(t *testing.T) {
	s := start(t)
	const senders, each = 6, 4
	var group sync.WaitGroup
	for sender := range senders {
		calls := s.client("k05", anna)
		group.Go(func() {
			for number := range each {
				ctx, cancel := callctx.With(t.Context(), callctx.NewCall("learn"))
				call, _ := callctx.From(ctx)
				body := answered()
				body["run"] = call.Run
				input := client.Input{Header: keyed(string(call.Run)), Body: body}
				if _, err := calls.Call(ctx, "recordRun", input, nil); err != nil {
					t.Errorf("record %d of sender %d: %v", number, sender, err)
				}
				cancel()
			}
		})
	}
	group.Wait()
	counts := s.text(`SELECT concat_ws(' ', (SELECT count(*) FROM record), (SELECT count(*) FROM holder),
(SELECT count(*) FROM hash_key))`)
	if counts != "24 1 1" {
		t.Errorf("records, people and keys: %s", counts)
	}
}
