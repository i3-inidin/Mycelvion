// Tests of the running unit: what a crossing gets as an answer, and what is in the evidence then.

package main

import (
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestAllowIsRecordedBeforeItLeaves(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	asked := time.Now()
	decided, err := stage.asks(anna).Decide(under(t, answering), decision.Question{
		Action: "read", Resource: document("doc 1@2", "g-team"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decided.Allowed() || !slices.Equal(decided.Rules, []string{"default.read.source-rights-groups"}) {
		t.Errorf("decision %+v", decided)
	}
	if end := decided.ValidUntil; end.Before(asked.Add(5*time.Second)) || end.After(time.Now().Add(10*time.Second)) {
		t.Errorf("may be used again until %s", end)
	}
	expected := map[string]any{
		"decision_id": string(decided.ID), "decision": "allowed", "action": "read",
		"resource": "Document/doc%201%402", "rules": []any{"default.read.source-rights-groups"},
		"policy_version": decided.PolicyVersion,
	}
	if fields := stage.entry("f.access"); !reflect.DeepEqual(fields, expected) {
		t.Errorf("entry %v", fields)
	}
	if entry := stage.Chain.Only(t, "f.access"); entry.Principal != anna || entry.Purpose != answering {
		t.Errorf("entry of %s for %s", entry.Principal, entry.Purpose)
	}
}

func TestDenialIsAnAnswer(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	question := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	decided, err := stage.asks(bob).Decide(under(t, answering), question)
	if err != nil {
		t.Fatal(err)
	}
	if decided.Allowed() || !decided.ValidUntil.IsZero() || len(decided.Rules) != 0 {
		t.Errorf("decision %+v", decided)
	}
	expected := map[string]any{
		"decision_id": string(decided.ID), "decision": "denied", "action": "read", "resource": "Document/doc-1",
		"step": 6.0, "reason": "no_permit", "policy_version": decided.PolicyVersion,
	}
	if fields := stage.entry("f.access"); !reflect.DeepEqual(fields, expected) {
		t.Errorf("entry %v", fields)
	}
}

// A person must not learn from the time of an answer whether something exists that they may not see.
// So a denial asks the same neighbours as an allow and takes about as long.
func TestDenialTakesAsLongAsAnAllow(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	clients := map[wire.Pseudonym]*decision.Client{anna: stage.asks(anna), bob: stage.asks(bob)}
	took := map[wire.Pseudonym][]time.Duration{}
	question := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	const rounds = 40
	for range rounds {
		for person, asks := range clients {
			started := time.Now()
			if _, err := asks.Decide(under(t, answering), question); err != nil {
				t.Fatal(err)
			}
			took[person] = append(took[person], time.Since(started))
		}
	}
	middle := func(person wire.Pseudonym) time.Duration {
		slices.Sort(took[person])
		return took[person][rounds/2]
	}
	allow, deny := middle(anna), middle(bob)
	if allow > 3*deny || deny > 3*allow {
		t.Errorf("an allow takes %s, a denial %s", allow, deny)
	}
	if entries := len(stage.Chain.Entries("f.access")); entries != 2*rounds {
		t.Errorf("%d entries for %d decisions", entries, 2*rounds)
	}
}

func TestBatchHasOneEntryThatCoversEveryResult(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	decided, err := stage.asks(anna).DecideAll(under(t, answering), "read", []decision.Resource{
		document("doc-1", "g-team"), document("doc-2", "g-board"), document("doc-3", "g-team"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(decided.Results, []bool{true, false, true}) {
		t.Errorf("results %v", decided.Results)
	}
	groups := []string{"default.read.source-rights-groups"}
	if !reflect.DeepEqual(decided.Rules, [][]string{groups, {}, groups}) {
		t.Errorf("rules %v", decided.Rules)
	}
	expected := map[string]any{
		"decision_id": string(decided.ID), "action": "read", "items": 3.0, "allowed": 2.0,
		"items_hash":     string(wire.SHA256([]byte(`[["doc-1",true],["doc-2",false],["doc-3",true]]`))),
		"policy_version": decided.PolicyVersion,
	}
	if fields := stage.entry("k03.decision.batch"); !reflect.DeepEqual(fields, expected) {
		t.Errorf("entry %v", fields)
	}
}

func TestQuestionThatIsNotUnderstoodIsRefused(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	unclear := document("doc-2", "g-team")
	delete(unclear.Attributes, "area")
	_, err := stage.asks(anna).DecideAll(under(t, answering), "read", []decision.Resource{
		document("doc-1", "g-team"), unclear,
	})
	received, answered := client.Received(err)
	if !answered || received.Code != "k03.invalid.request" {
		t.Fatalf("error %v", err)
	}
	if received.Detail != "items[1]: attribute area is missing" {
		t.Errorf("detail %q", received.Detail)
	}
	if entries := stage.Chain.Entries("k03.decision.batch"); len(entries) != 0 {
		t.Errorf("%d decisions about something K03 does not understand", len(entries))
	}
}

// Whatever K03 cannot find out ends in a halt. It is neither an allow nor a denial, and the evidence
// has no decision.
func TestWithoutItsNeighboursTheUnitHalts(t *testing.T) {
	for name, test := range map[string]struct {
		change   func(stage *stage)
		expected string
	}{
		"K02 does not answer": {func(stage *stage) {
			stage.directory.fail("halted.provider")
		}, "k03.halted.provider"},
		"K13 does not answer": {func(stage *stage) {
			stage.Chain.Fail("halted.provider")
		}, "k03.halted.evidence"},
		"K14 halts everything": {func(stage *stage) {
			stage.Halts.Set(halt.Halt{Scope: halt.Installation})
		}, "k03.halted.halt"},
		"K14 halts the action": {func(stage *stage) {
			stage.Halts.Set(halt.Halt{Scope: halt.ActionType, Target: "read"})
		}, "k03.halted.halt"},
	} {
		t.Run(name, func(t *testing.T) {
			stage := start(t, trusttest.New(t), nil)
			test.change(stage)
			if got := stage.halted(); got != test.expected {
				t.Errorf("the unit answers %q", got)
			}
		})
	}
}

// Nobody could end a halt if the decision about it were halted too.
func TestHaltCanBeEndedDuringAHalt(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	if got := stage.halted(); got != "k03.halted.halt" {
		t.Fatalf("the unit answers %q during a halt", got)
	}
	question := decision.Question{Action: "halt.release", Resource: decision.Resource{
		Type: "HaltScope", ID: "agent/a-01h2xcejqtf2nbrexx3vqjhp44", Attributes: map[string]any{"scope": "agent"},
	}}
	for person, allowed := range map[wire.Pseudonym]bool{anna: true, bob: false} {
		calls := stage.calls("k14", callctx.Token{Subject: person})
		var decided decision.Decision
		_, err := calls.Call(under(t, "operations"), "decide", client.Input{Body: question}, &decided)
		if err != nil || decided.Allowed() != allowed {
			t.Errorf("%s: %+v, %v", person, decided, err)
		}
	}
}

func TestRoleCountsInItsAreaOnly(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	stage.directory.change(bob, "areas", []string{"default", "sales"})
	stage.directory.change(bob, "roles", []map[string]string{{"role": "halt-operators", "area": "default"}})
	question := decision.Question{Action: "halt.release", Resource: decision.Resource{
		Type: "HaltScope", ID: "agent/a-01h2xcejqtf2nbrexx3vqjhp44", Attributes: map[string]any{"scope": "agent"},
	}}
	for area, allowed := range map[wire.Area]bool{"default": true, "sales": false} {
		calls := stage.calls("k14", callctx.Token{Subject: bob, Area: area})
		var decided decision.Decision
		_, err := calls.Call(under(t, "operations"), "decide", client.Input{Body: question}, &decided)
		if err != nil || decided.Allowed() != allowed {
			t.Errorf("in the area %s: %+v, %v", area, decided, err)
		}
	}
}

func TestEveryTokenOfAnAgentIsRefused(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	delegation := wire.NewID()
	calls := stage.calls("k11", callctx.Token{
		Subject: anna, Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}, Delegation: delegation,
		Autonomy: "supervised", Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	})
	var decided decision.Decision
	question := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	_, err := calls.Call(under(t, "act-on-behalf"), "decide", client.Input{Body: question}, &decided)
	if err != nil || decided.Allowed() {
		t.Fatalf("decision %+v, %v", decided, err)
	}
	fields := stage.entry("f.access")
	if fields["step"] != 4.0 || fields["reason"] != "agents_closed" || fields["delegation"] != string(delegation) {
		t.Errorf("entry %v", fields)
	}
}

func TestCataloguesAreSentOnce(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	calls := stage.calls("k10", callctx.Token{Subject: anna})
	var found struct {
		Contract string `json:"contract"`
		Purposes []struct {
			ID string `json:"id"`
		} `json:"purposes"`
	}
	first, err := calls.Call(under(t, "system.catalogues"), "getCatalogues", client.Input{}, &found)
	if err != nil {
		t.Fatal(err)
	}
	if found.Contract != "k03.catalogues.v1" || len(found.Purposes) == 0 {
		t.Errorf("catalogues %+v", found)
	}
	tag := first.Header.Get("ETag")
	for given, expected := range map[string]int{
		tag: http.StatusNotModified, `"other", ` + tag: http.StatusNotModified, `"other"`: http.StatusOK,
	} {
		again, err := calls.Call(under(t, "system.catalogues"), "getCatalogues",
			client.Input{Header: http.Header{"If-None-Match": {given}}}, nil)
		if err != nil || again.Status != expected || (len(again.Body) == 0) != (expected == http.StatusNotModified) {
			t.Errorf("with %s: %+v, %v", given, again, err)
		}
	}
}

// Without the event transport the unit decides, but somebody has to know.
func TestHealthTellsAMissingTransport(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	var health struct {
		State         string `json:"state"`
		PolicyVersion string `json:"policy_version"`
	}
	calls := stage.calls("k15", callctx.Token{})
	if _, err := calls.Call(under(t, answering), "health", client.Input{}, &health); err != nil {
		t.Fatal(err)
	}
	if health.State != "degraded" || len(health.PolicyVersion) != 64 {
		t.Errorf("health %+v", health)
	}
}
