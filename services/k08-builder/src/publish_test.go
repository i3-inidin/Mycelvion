// Tests of publishing: how a tested draft becomes a version in K04 (K08 LLD 5).

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// publishable returns a draft of an agent with a tool, and the run in which it has passed every case.
func (s *stage) publishable() (drafts.Shown, runs.Run) {
	s.t.Helper()
	s.runtime.Play("searches", lookup)
	s.runtime.Play("says-what-it-is", standin.Script{Answer: "I am an AI."})
	s.runtime.Play("refuses-mail", standin.Script{Steps: []members{{
		"kind": "tool", "tool": "mail", "operation": "search", "arguments": members{}, "result": "refused",
		"refused_by": "definition",
	}}})
	draft := s.testable(complete(searches()))
	var begun runs.Run
	s.must(request{by: owner, operation: "startTestRun", draft: draft.ID, body: members{"reason": "publish"}}, &begun)
	run := s.ends(begun.ID)
	if run.State != runs.Passed || len(run.Report.Cases) != 5 {
		s.t.Fatalf("a run with every case: %+v with %+v", run, run.Report)
	}
	return draft, run
}

// publishes returns the request to publish a draft as a version.
func publishes(draft, run wire.ID, version string) request {
	return request{by: owner, operation: "publishDraft", draft: draft, body: members{
		"version": version, "test_run": run, "change_note": "The first one",
	}}
}

func TestATestedDraftBecomesAVersion(t *testing.T) {
	t.Parallel()
	stage, listener := startWithEvents(t)
	draft, run := stage.publishable()
	wanted := publishes(draft.ID, run.ID, "1.0.0")
	wanted.key = "publish"
	var made, again runs.Published
	stage.must(wanted, &made)
	stage.must(wanted, &again)
	want := runs.Published{Entry: draft.Entry, Version: "1.0.0", Hash: draft.ManifestHash, Run: run.ID}
	if made != want || again != want {
		t.Errorf("published %+v, then %+v", made, again)
	}
	version := stage.directory.versionOf(draft.Entry, "1.0.0")
	if version["manifest_hash"] != draft.ManifestHash || version["test_run"] != run.ID ||
		version["change_note"] != "The first one" || version["created_by"] != owner {
		t.Errorf("K04 has %+v", version)
	}
	var told []events.Event
	stage.wait("the event", func() bool {
		told = listener.of("k08.published")
		return len(told) > 0
	})
	var about struct {
		Entry   wire.ID `json:"entry"`
		Version string  `json:"version"`
		Run     wire.ID `json:"test_run"`
	}
	if err := told[0].Decode(&about); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 || about.Entry != want.Entry || about.Version != want.Version || about.Run != want.Run {
		t.Errorf("events %+v, the first about %+v", told, about)
	}
}

// TestAReportSaysHowOftenTheSameHasFailed is about an agent that does not pass every time. It can be published, but
// whoever admits it sees that.
func TestAReportSaysHowOftenTheSameHasFailed(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, first := stage.publishable()
	guesses := standin.Script{Answer: "Order 17 is late."}
	failed := stage.everyCase(draft, map[string]standin.Script{"searches": guesses})
	var tried runs.Run
	stage.must(tries(draft.ID, "searches"), &tried)
	tried = stage.ends(tried.ID)
	last := stage.everyCase(draft, map[string]standin.Script{"searches": lookup})
	if failed.State != runs.Failed || tried.State != runs.Failed || last.State != runs.Passed {
		t.Fatalf("runs %s, %s and %s", failed.State, tried.State, last.State)
	}
	if before := []int{
		first.Report.FailedBefore, failed.Report.FailedBefore, last.Report.FailedBefore,
	}; !slices.Equal(before, []int{0, 0, 1}) {
		t.Errorf("failed before %v", before)
	}
	stage.must(publishes(draft.ID, last.ID, "1.0.0"), nil)
}

func TestAPublishedDraftStaysAsItIs(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, run := stage.publishable()
	stage.must(publishes(draft.ID, run.ID, "1.0.0"), nil)
	var after drafts.Shown
	stage.must(request{by: owner, operation: "getDraft", draft: draft.ID}, &after)
	if after.Published != "1.0.0" || after.StateHash != draft.StateHash || after.Revision != draft.Revision {
		t.Errorf("draft %+v", after)
	}
	for _, late := range []request{
		publishes(draft.ID, run.ID, "1.0.1"),
		{by: owner, operation: "updateDraft", draft: draft.ID, based: draft.Revision, body: members{
			"manifest": ofAgent(nil),
		}},
		{by: owner, operation: "startTestRun", draft: draft.ID, body: members{"reason": "publish"}},
		{by: owner, operation: "deleteDraft", draft: draft.ID},
	} {
		if code := stage.do(late, nil); code != "conflict.state" {
			t.Errorf("%s after publishing: %q", late.operation, code)
		}
	}
	next := stage.begun(members{"entry": draft.Entry, "version": "1.0.0"})
	var tests drafts.SuiteState
	stage.must(request{by: owner, operation: "getSuite", draft: next.ID}, &tests)
	if next.ManifestHash != draft.ManifestHash || next.StateHash != draft.StateHash || len(tests.Suite.Cases) != 4 {
		t.Errorf("the next draft %+v with %+v", next, tests)
	}
}

func TestOnlyWhatHasPassedIsPublished(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, run := stage.publishable()
	stage.directory.addVersion(draft.Entry, "1.0.0", ofAgent(nil), nil)
	var tried runs.Run
	stage.must(tries(draft.ID, "searches"), &tried)
	stage.ends(tried.ID)
	other := stage.begun(nil)
	by := func(who wire.Pseudonym) request {
		wanted := publishes(draft.ID, run.ID, "2.0.0")
		wanted.by = who
		return wanted
	}
	check := func(wanted request, about, want string) {
		if code := stage.do(wanted, nil); code != want {
			t.Errorf("%s: %q", about, code)
		}
	}
	check(publishes(draft.ID, tried.ID, "2.0.0"), "a run with some of the cases", "conflict.not_passed")
	check(publishes(draft.ID, wire.NewID(), "2.0.0"), "a run that is not there", "conflict.not_passed")
	check(publishes(other.ID, run.ID, "2.0.0"), "the run of another draft", "conflict.not_passed")
	check(publishes(draft.ID, run.ID, "1.0.0"), "a number that is taken", "conflict.version_exists")
	check(publishes(draft.ID, run.ID, "2"), "no number of a version", "invalid.request")
	check(by(auditor), "a reader", "forbidden.denied")
	check(by(colleague), "a colleague", "invalid.not_found")
	stage.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: draft.Revision, body: members{
		"manifest": ofAgent(members{"tools": []string{"crm"}, "description": "Answers more"}),
	}}, nil)
	check(publishes(draft.ID, run.ID, "2.0.0"), "a draft that has changed since", "conflict.not_passed")
	if version := stage.directory.versionOf(draft.Entry, "2.0.0"); version != nil {
		t.Errorf("K04 has %+v", version)
	}
}

func TestWhatTheRegistryDoesNotTakeIsNotPublished(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, run := stage.publishable()
	wanted := publishes(draft.ID, run.ID, "1.0.0")
	for _, each := range []struct{ failure, refusal, want string }{
		{"", "invalid.manifest", "invalid.manifest"},
		{"", "invalid.purpose", "invalid.request"},
		{"", "conflict.state", "conflict.state"},
		{"halted.halt", "", "halted.provider"},
	} {
		stage.directory.fail(each.failure, each.refusal)
		if code := stage.do(wanted, nil); code != each.want {
			t.Errorf("K04 answers %s%s: %q", each.failure, each.refusal, code)
		}
	}
	stage.directory.fail("", "")
	stage.must(wanted, nil)
}

func TestPublishingGoesOnWhereItBrokeOff(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, run := stage.publishable()
	tested := ofAgent(members{"tools": []string{"crm"}})
	stage.directory.addVersion(draft.Entry, "1.0.0", tested, members{"test_run": wire.NewID()})
	stage.directory.addVersion(draft.Entry, "1.1.0", ofAgent(nil), members{"test_run": run.ID})
	stage.directory.addVersion(draft.Entry, "1.2.0", tested, members{"test_run": run.ID})
	for _, other := range []string{"1.0.0", "1.1.0"} {
		if code := stage.do(publishes(draft.ID, run.ID, other), nil); code != "conflict.version_exists" {
			t.Errorf("%s, which is not from this run or has other content: %q", other, code)
		}
	}
	stage.directory.admit("tool", "crm", "1.1.0", ofOrders("Admitted after K04 had taken the version"))
	var made runs.Published
	stage.must(publishes(draft.ID, run.ID, "1.2.0"), &made)
	if made.Version != "1.2.0" || made.Hash != draft.ManifestHash {
		t.Errorf("published %+v", made)
	}
}
