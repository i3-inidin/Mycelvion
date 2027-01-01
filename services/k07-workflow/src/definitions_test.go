// Tests of registering and offering definitions (K07 LLD 2.1 and 3).

package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
)

func TestAWorkflowCanBeStartedOnceSomebodyHasAdmittedIt(t *testing.T) {
	stage := begin(t)
	made, code, detail := stage.register(order{by: author, text: text(t, "invoice-intake")})
	if code != "" {
		t.Fatalf("%s: %s", code, detail)
	}
	if made.Name != "invoice-intake" || made.State != library.Proposed || made.Entry == "" ||
		made.Inputs["invoice"].Title != "Invoice" {
		t.Errorf("registered %+v", made)
	}
	if found := stage.offered(author); found != "" {
		t.Errorf("before anybody has admitted it there is %q", found)
	}
	stage.directory.admit(t, "invoice-intake", "1.2.0")
	if found := stage.offered(author); found != "invoice-intake 1.2.0" {
		t.Errorf("the owner may start %q", found)
	}
	stage.directory.retire("invoice-intake")
	if found := stage.offered(author); found != "" {
		t.Errorf("after the end of the workflow there is %q", found)
	}
}

func TestK03DecidesWhoIsOfferedAWorkflow(t *testing.T) {
	stage := begin(t)
	stage.admitted()
	if found := stage.offered(colleague) + stage.offered(outsider); found != "" {
		t.Errorf("others may start %q", found)
	}
	asked := stage.Rules.Asked()
	if len(asked) != 1 || asked[0].Resource.ID != "workflow:invoice-intake" || asked[0].Subject != colleague {
		t.Errorf("K03 was asked %+v", asked)
	}
}

func TestWhileANewVersionWaitsTheOneBeforeItGoesOn(t *testing.T) {
	stage := begin(t)
	stage.admitted()
	next := text(t, "invoice-intake", "version: 1.2.0", "version: 1.3.0")
	made, code, detail := stage.register(order{by: author, text: next, late: true})
	if code != "" || made.State != library.Proposed {
		t.Errorf("the next version is %+v: %s, %s", made, code, detail)
	}
	for range 2 {
		if found := stage.offered(author); found != "invoice-intake 1.2.0" {
			t.Errorf("the owner may start %q", found)
		}
	}
	if calls := stage.directory.calls("getVersion"); calls != 1 {
		t.Errorf("the definition was read %d times", calls)
	}
	stage.directory.admit(t, "invoice-intake", "1.3.0")
	if found := stage.offered(author); found != "invoice-intake 1.3.0" {
		t.Errorf("after the admission of the next version the owner may start %q", found)
	}
}

func TestWhatIsWrongWithADefinitionIsNamed(t *testing.T) {
	stage := begin(t)
	for name, each := range map[string]struct {
		text       string
		late       bool
		code, tell string
	}{
		"no YAML": {text: "name: [", code: "invalid.definition", tell: "text: "},
		"no JSON": {text: "name: &a b\nversion: *a", code: "invalid.definition", tell: "line 1: anchors"},
		"no version": {
			text: text(t, "invoice-intake", "version: 1.2.0\n", ""),
			code: "invalid.definition", tell: "lacks version",
		},
		"a way to nowhere": {
			text: text(t, "invoice-intake", "else: check", "else: ask"),
			code: "invalid.definition", tell: "/steps/1/else: there is no step ask",
		},
		"an unknown purpose": {
			text: text(t, "invoice-intake", "purpose: act-on-behalf", "purpose: fun"),
			code: "invalid.definition", tell: "/purpose: the installation does not have it",
		},
		"a purpose for reading": {
			text: text(t, "invoice-intake", "purpose: act-on-behalf", "purpose: answer-question"),
			code: "invalid.definition", tell: "/purpose: nothing is done for it",
		},
		"a data class that the purpose does not have": {
			text: text(t, "invoice-intake", "data_class: confidential # the payment", "data_class: restricted"),
			code: "invalid.definition", tell: "/steps/4/data_class: the purpose act-on-behalf does not allow",
		},
		"no risk class": {text: text(t, "invoice-intake"), late: true, code: "invalid.request", tell: "risk_class"},
	} {
		_, code, detail := stage.register(order{by: author, text: each.text, late: each.late})
		if code != each.code || !strings.Contains(detail, each.tell) {
			t.Errorf("%s: %s, %s", name, code, detail)
		}
	}
	for _, operation := range []string{"registerEntry", "registerVersion", "requestAdmission"} {
		if calls := stage.directory.calls(operation); calls != 0 {
			t.Errorf("K04 has got %d calls of %s", calls, operation)
		}
	}
}

func TestAnAttemptThatStoppedGoesOn(t *testing.T) {
	stage := begin(t)
	wanted := order{by: author, text: text(t, "invoice-intake"), key: "one"}
	for _, operation := range []string{"registerEntry", "registerVersion", "requestAdmission"} {
		stage.directory.fail(operation, "halted.provider")
		if _, code, _ := stage.register(wanted); code != "halted.provider" {
			t.Errorf("without %s: %q", operation, code)
		}
		stage.directory.fail(operation, "")
	}
	for _, key := range []string{"one", "two"} {
		wanted.key = key
		if made, code, detail := stage.register(wanted); code != "" || made.State != library.Proposed {
			t.Errorf("with the key %s: %+v, %s, %s", key, made, code, detail)
		}
	}
	if calls := stage.directory.calls("requestAdmission"); calls != 2 {
		t.Errorf("K04 was asked %d times for an admission, once without an answer", calls)
	}
	stage.directory.admit(t, "invoice-intake", "1.2.0")
	if made, code, _ := stage.register(wanted); code != "" || made.State != library.Admitted {
		t.Errorf("after the admission: %+v, %s", made, code)
	}
}

func TestK04DecidesWhatIsRegistered(t *testing.T) {
	stage := begin(t)
	if _, code, detail := stage.register(order{by: author, text: text(t, "invoice-intake")}); code != "" {
		t.Fatalf("%s: %s", code, detail)
	}
	other := text(t, "invoice-intake", "timeout: P2D", "timeout: P3D")
	for name, each := range map[string]struct {
		order
		code, tell string
	}{
		"another content": {order{by: author, text: other}, "conflict.registered", "1.2.0 is registered with another"},
		"a taken name":    {order{by: colleague, text: other}, "conflict.registered", "K04: another entry has"},
	} {
		if _, code, detail := stage.register(each.order); code != each.code || !strings.Contains(detail, each.tell) {
			t.Errorf("%s: %s, %s", name, code, detail)
		}
	}
	next := order{by: author, text: text(t, "invoice-intake", "version: 1.2.0", "version: 1.3.0")}
	for reason, want := range map[string]string{
		"invalid.manifest": "invalid.definition", "conflict.state": "conflict.registered",
		"conflict.idempotency": "conflict.idempotency", "invalid.kind_not_enabled": "invalid.request",
		"forbidden.denied": "forbidden.denied", "halted.provider": "halted.provider",
	} {
		stage.directory.fail("registerVersion", reason)
		if _, code, _ := stage.register(next); code != want {
			t.Errorf("K04 says %s: %q", reason, code)
		}
	}
}

func TestOnlyWhatPassesTheChecksIsOffered(t *testing.T) {
	stage := begin(t)
	step := members{"id": "ask", "kind": "task", "title": "Have a look", "assignee": members{"group": "works"}}
	workflow := func(name string, more members) members {
		made := members{
			"name": name, "version": "1.0.0", "purpose": "act-on-behalf", "steps": []members{step},
		}
		maps.Copy(made, more)
		return made
	}
	stage.directory.add(t, "second", "works", workflow("second", nil))
	stage.directory.add(t, "first", "works", workflow("first", nil))
	stage.directory.add(t, "elsewhere", "trade", workflow("elsewhere", nil))
	stage.directory.add(t, "handed-over", "works", workflow("handed-over", members{
		"trigger": members{"event": "k01.handover", "front": "support"},
	}))
	stage.directory.add(t, "broken", "works", workflow("broken", members{"steps": []members{step, step}}))
	for range 2 {
		if found := stage.offered(author); found != "first 1.0.0, second 1.0.0" {
			t.Errorf("the owner may start %q", found)
		}
	}
	told := strings.Count(strings.Join(stage.unit.Log.Messages(), "\n"), "does not pass the checks")
	if told != 1 {
		t.Errorf("the log says %d times that a workflow does not pass", told)
	}
	for _, fail := range []func(reason string){
		stage.Rules.Fail, func(reason string) { stage.directory.fail("checkAdmission", reason) },
	} {
		fail("halted.provider")
		if code, _ := stage.call(author, "listDefinitions", client.Input{}, nil); code != "halted.provider" {
			t.Errorf("without an answer: %q", code)
		}
		fail("")
	}
}
