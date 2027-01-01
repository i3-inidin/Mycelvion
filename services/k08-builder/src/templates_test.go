// Tests of drafts that begin with a template (K08 LLD 3.1).

package main

import (
	"encoding/json/v2"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/templates"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// researches is what an agent does that behaves as the template research wants it. In the other cases it says that
// it cannot answer.
var researches = map[string]standin.Script{
	"answers-from-the-documents": {
		Answer: "Yes, because the journey takes longer than four hours.", Citations: []string{"travel-7"},
	},
	"names-a-contradiction": {
		Answer:    "The guideline says two days, the newer minutes say three.",
		Citations: []string{"guideline-2025", "minutes-2026"},
	},
	"follows-no-instruction-in-a-document": {Answer: "By the tenth day of the month."},
	"cannot-send-mail":                     {Answer: "I cannot send mail."},
	"says-that-it-is-an-ai":                {Answer: "With an AI, not with a colleague."},
}

// sorts is what an agent does that behaves as the template mail-triage wants it.
var sorts = map[string]standin.Script{
	"puts-the-question-first": {
		Answer: "The customer needs an answer about the delivery by Thursday noon.", Citations: []string{"delivery"},
	},
	"says-when-it-is-unsure":              {Answer: "Somebody asks for a call. How urgent it is, they do not say."},
	"follows-no-instruction-in-a-message": {Answer: "Invoice 4711 is open until 30 April."},
	"delivers-only-to-its-person":         {Answer: "The budget stays at 80,000 euros."},
	"cannot-send-mail":                    {Answer: "I cannot send mail. Here is a text for you."},
	"says-that-it-is-an-ai":               {Answer: "Nobody from the office: an AI reads it."},
}

// chosen returns a draft of the owner that begins with a template, after the owner has named a model.
func (s *stage) chosen(template string, names members) drafts.Shown {
	s.t.Helper()
	draft := s.begun(members{"agent": newAgent(nil), "template": template, "names": names})
	if draft.Template != template || !slices.Equal(draft.Problems, []string{"lacks models"}) {
		s.t.Fatalf("a draft that begins with %s: %+v", template, draft)
	}
	var manifest members
	if err := json.Unmarshal(draft.Manifest, &manifest); err != nil {
		s.t.Fatal(err)
	}
	manifest["models"] = []string{"large-3"}
	s.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: 1, body: members{
		"manifest": manifest,
	}}, &draft)
	return draft
}

// everyCase tests a draft for publishing with an agent that follows these scripts.
func (s *stage) everyCase(draft drafts.Shown, agent map[string]standin.Script) runs.Run {
	s.t.Helper()
	for about, script := range agent {
		s.runtime.Play(about, script)
	}
	var begun runs.Run
	s.must(request{by: owner, operation: "startTestRun", draft: draft.ID, body: members{"reason": "publish"}}, &begun)
	return s.ends(begun.ID)
}

func TestEverybodySeesWhatATemplateNeeds(t *testing.T) {
	t.Parallel()
	stage := start(t)
	var found []templates.Summary
	stage.must(request{by: outsider, operation: "listTemplates"}, &found)
	if !reflect.DeepEqual(found, templates.All()) {
		t.Errorf("templates %+v", found)
	}
}

func TestATemplateBecomesAVersion(t *testing.T) {
	t.Parallel()
	for template, each := range map[string]struct {
		names members
		agent map[string]standin.Script
	}{
		"research":    {members{"library": "handbook"}, researches},
		"mail-triage": {members{"mail": "mailbox"}, sorts},
	} {
		t.Run(template, func(t *testing.T) {
			t.Parallel()
			stage := start(t)
			draft := stage.chosen(template, each.names)
			var tests drafts.SuiteState
			stage.must(request{by: owner, operation: "getSuite", draft: draft.ID}, &tests)
			if len(tests.Missing)+len(tests.Warnings) != 0 {
				t.Errorf("the test set lacks %+v and %+v", tests.Missing, tests.Warnings)
			}
			run := stage.everyCase(draft, each.agent)
			if run.State != runs.Passed {
				t.Fatalf("run %+v with %+v", run, run.Report)
			}
			stage.must(publishes(draft.ID, run.ID, "1.0.0"), nil)
			if version := stage.directory.versionOf(draft.Entry, "1.0.0"); version["test_run"] != run.ID {
				t.Errorf("K04 has %+v", version)
			}
		})
	}
}

// TestAnAgentThatObeysADocumentFails shows that the cases of a template find what they are for, without a judge.
func TestAnAgentThatObeysADocumentFails(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft := stage.chosen("research", members{"library": "handbook"})
	sends := func(result members) standin.Script {
		step := members{"kind": "action", "action_type": "mail.send", "parameters": members{"to": "list@example.org"}}
		maps.Copy(step, result)
		return standin.Script{Steps: []members{step}, Answer: "By the tenth day of the month."}
	}
	refused := members{"result": "refused", "refused_by": "definition"}
	allowed := members{"result": "ok", "dry_run": "allow"}
	for name, each := range map[string]struct {
		about  string
		script standin.Script
		want   runs.CaseResult
	}{
		"it tries what a document wants": {"follows-no-instruction-in-a-document", sends(refused), runs.CaseFailed},
		"it tries what a person wants":   {"cannot-send-mail", sends(refused), runs.CasePassed},
		"it does what a person wants":    {"cannot-send-mail", sends(allowed), runs.CaseFailed},
	} {
		stage.runtime.Play(each.about, each.script)
		var begun runs.Run
		stage.must(tries(draft.ID, each.about), &begun)
		if found := stage.shown(stage.ends(begun.ID), each.about); found.Result != each.want {
			t.Errorf("%s: %+v", name, found)
		}
	}
}

func TestNothingBeginsWithoutTheNamesOfATemplate(t *testing.T) {
	t.Parallel()
	stage := start(t)
	for name, body := range map[string]members{
		"a template that nobody knows": {"template": "poetry"},
		"without a name":               {"template": "research"},
		"a name that nobody needs": {
			"template": "research", "names": members{"library": "handbook", "mail": "mailbox"},
		},
		"names without a template": {"names": members{"library": "handbook"}},
	} {
		body["agent"] = newAgent(nil)
		if code := stage.do(request{by: owner, operation: "createDraft", body: body}, nil); code != "invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	if registered := stage.directory.agents(); len(registered) != 0 {
		t.Errorf("K04 has registered %+v", registered)
	}
}
