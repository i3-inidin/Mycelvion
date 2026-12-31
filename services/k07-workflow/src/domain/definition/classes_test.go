package definition

import (
	"strings"
	"testing"
)

// ranks are the classes of an installation. The purpose of the examples does not have the last one.
var ranks = map[string]int{"public": 0, "internal": 1, "confidential": 2, "restricted": 3}

// allowed are the classes of the purpose of the examples.
var allowed = []string{"public", "internal", "confidential"}

func TestTheClassesOfTheStepsAreChecked(t *testing.T) {
	for _, each := range []struct{ name, old, now, place, what string }{
		{name: "as they are"},
		{"a class nobody knows", "data_class: confidential # the invoice", "data_class: secret",
			"/steps/0/data_class", "no data class secret"},
		{"a class the purpose does not have", "data_class: confidential # the payment", "data_class: restricted",
			"/steps/4/data_class", "the purpose act-on-behalf does not allow restricted"},
		{"an action below the agent that it reads", "data_class: confidential # the payment", "data_class: internal",
			"/steps/4/data_class", "is below that of extract"},
		{name: "an agent below the action", old: "data_class: confidential # the invoice", now: "data_class: public"},
	} {
		text := file(t, "invoice-intake")
		if !strings.Contains(text, each.old) {
			t.Fatalf("%s: the example does not have %q", each.name, each.old)
		}
		made, err := read(strings.Replace(text, each.old, each.now, 1))
		if err != nil {
			t.Fatalf("%s: %v", each.name, err)
		}
		found := made.CheckClasses(ranks, allowed)
		if each.what == "" && len(found) == 0 {
			continue
		}
		if len(found) != 1 || found[0].Place != each.place || !strings.Contains(found[0].What, each.what) {
			t.Errorf("%s: %v", each.name, found)
		}
	}
}

func TestTheClassOfARecordIsChecked(t *testing.T) {
	text := strings.NewReplacer(
		"purpose: act-on-behalf", "purpose: compliance-attestation",
		"member_task: { form", "member_task: { record_to: "+record+", form",
	).Replace(file(t, "every-kind"))
	made, err := read(text)
	if err != nil {
		t.Fatal(err)
	}
	if found := made.CheckClasses(ranks, allowed); len(found) != 0 {
		t.Errorf("as it is: %v", found)
	}
	found := made.CheckClasses(ranks, []string{"public", "internal"})
	if len(found) != 1 || found[0].Place != "/steps/8/member_task/record_to/data_class" {
		t.Errorf("a class that the purpose does not have: %v", found)
	}
}

func TestAStepWithoutAClassIsRefused(t *testing.T) {
	for old, place := range map[string]string{
		"    data_class: confidential # the invoice\n": "/steps/0",
		"    data_class: confidential # the payment\n": "/steps/4",
	} {
		text := file(t, "invoice-intake")
		without := strings.Replace(text, old, "", 1)
		if without == text {
			t.Fatalf("the example does not have %q", old)
		}
		_, err := read(without)
		if err == nil || !strings.Contains(err.Error(), place) || !strings.Contains(err.Error(), "data_class") {
			t.Errorf("without the class of %s: %v", place, err)
		}
	}
}
