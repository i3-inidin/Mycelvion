package definition

import (
	"strings"
	"testing"
)

// installed are the classes of an installation. The purpose of the examples does not have the last one.
func installed(allowed ...string) Classes {
	return Classes{
		Ranks:   map[string]int{"public": 0, "internal": 1, "confidential": 2, "restricted": 3},
		Allowed: allowed, Unlabelled: "confidential",
	}
}

func TestTheClassesOfTheStepsAreChecked(t *testing.T) {
	for _, each := range []struct{ name, old, now, place, what string }{
		{name: "as they are"},
		{"a class nobody knows", "data_class: confidential # the invoice", "data_class: secret",
			"/steps/0/data_class", "no data class secret"},
		{"a class the purpose does not have", "data_class: confidential # the payment", "data_class: restricted",
			"/steps/4/data_class", "the purpose act-on-behalf does not allow restricted"},
		{"an action below the agent that it reads", "data_class: confidential # the payment", "data_class: internal",
			"/steps/4/data_class", "is below that of extract"},
		{"an agent below the inputs", "data_class: confidential # the invoice", "data_class: public",
			"/steps/0/data_class", "is below that of inputs"},
		{"inputs with a class nobody knows", "inputs_data_class: internal", "inputs_data_class: secret",
			"/inputs_data_class", "no data class secret"},
		{name: "an agent below the action", old: "data_class: confidential # the invoice", now: "data_class: internal"},
	} {
		text := file(t, "invoice-intake")
		if !strings.Contains(text, each.old) {
			t.Fatalf("%s: the example does not have %q", each.name, each.old)
		}
		made, err := read(strings.Replace(text, each.old, each.now, 1))
		if err != nil {
			t.Fatalf("%s: %v", each.name, err)
		}
		found := made.CheckClasses(installed("public", "internal", "confidential"))
		if each.what == "" && len(found) == 0 {
			continue
		}
		if len(found) != 1 || found[0].Place != each.place || !strings.Contains(found[0].What, each.what) {
			t.Errorf("%s: %v", each.name, found)
		}
	}
}

// What people write has the class that the definition names, and otherwise that of content without a label.
func TestWhatPeopleWriteHasAClass(t *testing.T) {
	const (
		inputs = "inputs_data_class: internal\n"
		form   = "    data_class: internal # the rating\n"
	)
	// With these changes the action reads the form. No preview can show that before somebody has filled it in.
	rated := []string{
		"    preview: buy\n", "", "outputs, preview]", "outputs]",
		"'count': inputs.count", "'count': has(steps.approve) ? steps.approve.output.rating : 1",
	}
	for _, each := range []struct {
		name    string
		changes []string
		allowed []string
		places  string
	}{
		{"as it is", nil, []string{"internal"}, ""},
		{"a form that fits", rated, []string{"internal"}, ""},
		{"inputs without one", []string{inputs, ""}, []string{"internal", "confidential"},
			"/steps/0/data_class /steps/4/data_class"},
		{"a form without one", append([]string{form, ""}, rated...), []string{"internal", "confidential"},
			"/steps/4/data_class"},
		{"none for the purpose", []string{form, ""}, []string{"internal"}, "/forms/review/data_class"},
	} {
		made, err := read(strings.NewReplacer(each.changes...).Replace(file(t, "every-kind")))
		if err != nil {
			t.Fatalf("%s: %v", each.name, err)
		}
		var places []string
		for _, problem := range made.CheckClasses(installed(each.allowed...)) {
			places = append(places, problem.Place)
		}
		if found := strings.Join(places, " "); found != each.places {
			t.Errorf("%s: %q", each.name, found)
		}
	}
}

// The event of a trigger brings the inputs, so a definition without inputs of its own has to do with their class.
func TestWhatATriggerBringsHasAClass(t *testing.T) {
	made, err := read(file(t, "hand-over"))
	if err != nil {
		t.Fatal(err)
	}
	if found := made.CheckClasses(installed("internal", "confidential")); len(found) != 0 {
		t.Errorf("for a purpose with confidential content: %v", found)
	}
	if found := made.CheckClasses(installed("internal")); len(found) != 1 || found[0].Place != "/inputs_data_class" {
		t.Errorf("for a purpose without: %v", found)
	}
}

func TestTheClassOfARecordIsChecked(t *testing.T) {
	text := strings.NewReplacer(
		"purpose: act-on-behalf", "purpose: compliance-attestation",
		"member_task: { form", "member_task: { record_to: "+record+", form",
	).Replace(file(t, "every-kind"))
	for class, what := range map[string]string{
		"internal": "", "confidential": "does not allow", "public": "below that of the form review",
	} {
		made, err := read(strings.Replace(text, "data_class: internal,", "data_class: "+class+",", 1))
		if err != nil {
			t.Fatalf("%s: %v", class, err)
		}
		found := made.CheckClasses(installed("public", "internal"))
		if what == "" && len(found) == 0 {
			continue
		}
		if len(found) != 1 || found[0].Place != "/steps/8/member_task/record_to/data_class" ||
			!strings.Contains(found[0].What, what) {
			t.Errorf("%s: %v", class, found)
		}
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
