// Tests of admissions with their database, the evidence chain and the events (K04 LLD 2, 2.2 and 3).

package main

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

func TestTwoPeopleMakeAnAdmission(t *testing.T) {
	stage, listener := startWithEvents(t)
	large := stage.modelWith(nil, "1.0.0")
	var asked, made registry.Admission
	stage.must(asking(deputy, large, "1.0.0", nil), &asked)
	all := limits.Limits{DataClasses: []string{"public", "internal"}}
	if asked.State != registry.Proposed || !reflect.DeepEqual(asked.Limits, all) || asked.Reviewer != "" {
		t.Errorf("asked for %+v", asked)
	}
	later := fmt.Sprintf("%d-%02d-", asked.Requested.Year()+1, asked.Requested.Month())
	if !strings.HasPrefix(asked.Until.String(), later) {
		t.Errorf("valid until %s without a wish", asked.Until)
	}
	until := day(30)
	stage.must(deciding(reviewer, asked.ID, members{
		"limits": members{"data_classes": []string{"public"}}, "valid_until": until,
	}), &made)
	if found := stage.admission(asked.ID); !reflect.DeepEqual(found, made) {
		t.Errorf("read again %+v, not %+v", found, made)
	}
	if made.State != registry.Admitted || made.Reviewer != reviewer || made.Until.String() != until ||
		!reflect.DeepEqual(made.Limits.DataClasses, []string{"public"}) || made.Evidence.Hash == "" {
		t.Errorf("admission %+v", made)
	}
	proofs := stage.Chain.Entries("k04.admission")
	want := fmt.Sprint(members{
		"admission": made.ID, "entry": large.ID, "kind": "model", "version": "1.0.0", "area": "works",
		"change": "admitted", "risk_class": "limited", "manifest_hash": made.Hash,
		"limits_hash": wire.SHA256([]byte(`{"data_classes":["public"]}`)), "valid_until": wire.At(made.Until.End()),
		"reason_hash": wire.SHA256([]byte("It is needed for the reports")),
	})
	if len(proofs) != 2 || fields(t, proofs[1]) != want || proofs[1].Principal != reviewer {
		t.Errorf("proofs %+v, not %s", proofs, want)
	}
	stage.wait("both events", func() bool { return len(listener.data(t, "k04.admission.changed")) == 2 })
	told := listener.data(t, "k04.admission.changed")[1]
	delete(told, "evidence")
	if text := fmt.Sprint(told); text != fmt.Sprint(members{
		"admission": made.ID, "entry": large.ID, "kind": "model", "subject": "large-3", "version": "1.0.0",
		"area": "works", "state": "admitted", "valid_until": until,
	}) {
		t.Errorf("event %s", text)
	}
}

func TestNobodyAdmitsWhatTheyHadAPartIn(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil)
	if code := stage.addVersion(admin, large.ID, versionOf("1.0.0", ofModel(), nil)); code != "" {
		t.Fatal(code)
	}
	var asked registry.Admission
	stage.must(asking(deputy, large, "1.0.0", nil), &asked)
	for who, want := range map[wire.Pseudonym]string{
		owner: "forbidden.self_admission", admin: "forbidden.self_admission", deputy: "forbidden.self_admission",
		auditor: "forbidden.denied", colleague: "invalid.not_found", outsider: "invalid.not_found",
	} {
		if code := stage.do(deciding(who, asked.ID, nil), nil); code != want {
			t.Errorf("%s decides: %q", who, code)
		}
	}
	if found := stage.admission(asked.ID); found.State != registry.Proposed {
		t.Errorf("state %s", found.State)
	}
	if refused := stage.Chain.Entries("system.refused"); len(refused) != 3 {
		t.Errorf("%d proofs of three attempts to admit one's own work", len(refused))
	}
	var rejected registry.Admission
	stage.must(deciding(reviewer, asked.ID, members{"decision": "reject"}), &rejected)
	if rejected.State != registry.Rejected {
		t.Errorf("state %s", rejected.State)
	}
	if code := stage.do(deciding(reviewer, asked.ID, nil), nil); code != "conflict.state" {
		t.Errorf("a second decision: %q", code)
	}
}

func TestLimitsAndTimeOnlyGetNarrower(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	high := stage.modelWith(members{"subject": "large-4", "risk_class": "high"}, "1.0.0")
	for name, wrong := range map[string]request{
		"a wider data class": asking(owner, large, "1.0.0", members{
			"limits": members{"data_classes": []string{"confidential"}},
		}),
		"a limit of agents":     asking(owner, large, "1.0.0", members{"limits": members{"max_steps": 5}}),
		"a day that is over":    asking(owner, large, "1.0.0", members{"valid_until": day(-1)}),
		"more than a year":      asking(owner, large, "1.0.0", members{"valid_until": day(370)}),
		"more than half a year": asking(owner, high, "1.0.0", members{"valid_until": day(190)}),
	} {
		if code := stage.do(wrong, nil); code != "invalid.limits" {
			t.Errorf("%s: %q", name, code)
		}
	}
	var asked registry.Admission
	stage.must(asking(owner, large, "1.0.0", members{
		"limits": members{"data_classes": []string{"public"}}, "valid_until": day(20),
	}), &asked)
	for name, wrong := range map[string]members{
		"more than was asked for": {"limits": members{"data_classes": []string{"public", "internal"}}},
		"longer":                  {"valid_until": day(21)},
	} {
		if code := stage.do(deciding(reviewer, asked.ID, wrong), nil); code != "invalid.limits" {
			t.Errorf("a reviewer allows %s: %q", name, code)
		}
	}
}

func TestWhatCannotBeAdmitted(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	agent := stage.register(entry(registry.Agent, nil))
	if code := stage.addVersion(owner, agent.ID, versionOf("1.0.0", ofAgent(nil), nil)); code != "" {
		t.Fatal(code)
	}
	for name, wrong := range map[string]struct {
		request
		code string
	}{
		"an agent without tests": {asking(owner, agent, "1.0.0", nil), "unavailable.not_built"},
		"a missing version":      {asking(owner, large, "1.0.1", nil), "invalid.not_found"},
		"another area":           {asking(owner, large, "1.0.0", members{"area": "trade"}), "invalid.request"},
		"by a colleague":         {asking(colleague, large, "1.0.0", nil), "invalid.not_found"},
		"by an auditor":          {asking(auditor, large, "1.0.0", nil), "forbidden.denied"},
	} {
		if code := stage.do(wrong.request, nil); code != wrong.code {
			t.Errorf("%s: %q", name, code)
		}
	}
	stage.must(asking(owner, large, "1.0.0", nil), nil)
	if code := stage.do(asking(deputy, large, "1.0.0", nil), nil); code != "conflict.state" {
		t.Errorf("asking twice: %q", code)
	}
	if code := stage.change(owner, large.ID, members{"state": "retired"}); code != "" {
		t.Fatal(code)
	}
	if code := stage.do(asking(owner, large, "1.0.0", nil), nil); code != "conflict.state" {
		t.Errorf("a retired entry: %q", code)
	}
}

// Two versions are proposed, and several reviewers decide at the same moment. Each admission is decided
// once, and one of them is in force at the end.
func TestOneAdmissionIsInForce(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0", "2.0.0")
	var asked [2]registry.Admission
	for index, number := range []string{"1.0.0", "2.0.0"} {
		stage.must(asking(deputy, large, number, nil), &asked[index])
	}
	codes := make(chan string, 8)
	var everybody sync.WaitGroup
	for index := range cap(codes) {
		who := []wire.Pseudonym{admin, reviewer}[index/2%2]
		everybody.Go(func() { codes <- stage.do(deciding(who, asked[index%2].ID, nil), nil) })
	}
	everybody.Wait()
	close(codes)
	count := map[string]int{}
	for code := range codes {
		count[code]++
	}
	if count[""] != 2 || count["conflict.state"] != cap(codes)-2 {
		t.Errorf("answers %v", count)
	}
	states := []string{string(stage.admission(asked[0].ID).State), string(stage.admission(asked[1].ID).State)}
	if text := strings.Join(states, " "); text != "admitted superseded" && text != "superseded admitted" {
		t.Errorf("states %s", text)
	}
	var found []registry.Admission
	stage.must(request{by: auditor, operation: "listAdmissions", query: url.Values{"state": {"admitted"}}}, &found)
	if len(found) != 1 {
		t.Errorf("%d admissions in force", len(found))
	}
}

func TestAReviewedEntryStaysAsItWasReviewed(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	var asked registry.Admission
	stage.must(asking(deputy, large, "1.0.0", nil), &asked)
	try := func(when string, changes members, want string) {
		t.Helper()
		if code := stage.change(owner, large.ID, changes); code != want {
			t.Errorf("%s: %v: %q", when, changes, code)
		}
	}
	try("proposed", members{"responsible": colleague}, "conflict.state")
	try("proposed", members{"risk_class": "minimal"}, "conflict.state")
	try("proposed", members{"name": "Large, version 3"}, "")
	stage.must(deciding(reviewer, asked.ID, nil), nil)
	try("in force", members{"purpose": "learn"}, "conflict.state")
	try("in force", members{"responsible": colleague}, "")
	try("in force", members{"state": "retired"}, "")
	if found := stage.admission(asked.ID); found.State != registry.Revoked {
		t.Errorf("state %s after the end of the entry", found.State)
	}
}

func TestEveryAreaAdmitsAModelForItself(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(members{"area": "installation", "responsible": outsider}, "1.0.0")
	var works, trade registry.Admission
	stage.must(asking(owner, large, "1.0.0", nil), &works)
	stage.must(asking(outsider, large, "1.0.0", members{"area": "trade"}), &trade)
	if code := stage.do(asking(owner, large, "1.0.0", members{"area": "trade"}), nil); code != "invalid.request" {
		t.Errorf("asking for another area: %q", code)
	}
	for who, own := range map[wire.Pseudonym]wire.ID{owner: works.ID, outsider: trade.ID} {
		var found []registry.Admission
		stage.must(request{by: who, operation: "listAdmissions"}, &found)
		if len(found) != 1 || found[0].ID != own {
			t.Errorf("%s sees %+v", who, found)
		}
	}
	if code := stage.do(deciding(reviewer, trade.ID, nil), nil); code != "invalid.not_found" {
		t.Errorf("deciding for another area: %q", code)
	}
}

func TestWithoutProofNothingIsAdmitted(t *testing.T) {
	stage := start(t, nil)
	large := stage.modelWith(nil, "1.0.0")
	var asked registry.Admission
	stage.must(asking(deputy, large, "1.0.0", nil), &asked)
	stage.Chain.Fail("halted.provider")
	if code := stage.do(deciding(reviewer, asked.ID, nil), nil); code != "halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
	stage.Chain.Fail("")
	if found := stage.admission(asked.ID); found.State != registry.Proposed {
		t.Errorf("state %s", found.State)
	}
	stage.must(deciding(reviewer, asked.ID, nil), nil)
}
