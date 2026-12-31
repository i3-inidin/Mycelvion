package definition

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// file returns a definition of the tests.
func file(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile("testdata/" + name + ".yaml") //nolint:gosec // only the tests name files
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// read reads a definition that somebody has written in YAML.
func read(text string) (*Definition, error) {
	manifest, err := FromYAML([]byte(text))
	if err != nil {
		return nil, err
	}
	return Read(manifest)
}

func TestDefinitionsAreRead(t *testing.T) {
	for _, name := range []string{"invoice-intake", "every-kind", "hand-over"} {
		t.Run(name, func(t *testing.T) {
			first, err := read(file(t, name))
			if err != nil {
				t.Fatal(err)
			}
			if first.Hash != wire.SHA256(first.Manifest) {
				t.Errorf("the hash is %s, not that of the manifest", first.Hash)
			}
			again, err := Read(first.Manifest)
			if err != nil || again.Hash != first.Hash {
				t.Errorf("read from K04 it is another definition: %v", err)
			}
		})
	}
}

func TestStepsLeadOn(t *testing.T) {
	read, err := read(file(t, "every-kind"))
	if err != nil {
		t.Fatal(err)
	}
	for id, next := range map[string]string{"ask": "cheap", "approve": "approved", "announce": End} {
		if step, found := read.Step(id); !found || step.Next != next {
			t.Errorf("the step %s is %+v, and the one after it not %s", id, step, next)
		}
	}
	if step, _ := read.Step("approve"); time.Duration(step.Timeout) != 48*time.Hour || step.Form.Name() != "review" {
		t.Errorf("the task is %+v", step)
	}
	if _, found := read.Step(End); found {
		t.Error("the end is a step")
	}
}

// record is where a campaign hands the confirmations of its members.
const record = `{ agent: a-7k2m9x4q8w1e6r5t3y0u2i7o9p, scopes: ["write:target/course"], data_class: confidential,
      action_type: lms.attestation, tool: lms-gateway, target: "lms:courses" }`

func TestLimitsThatFitAreAccepted(t *testing.T) {
	text := strings.NewReplacer(
		"purpose: act-on-behalf", "purpose: compliance-attestation",
		"member_task: { form", "member_task: { record_to: "+record+", form",
		"[P7D, P14D]", "[P7D, P29DT23H]",
		"format: date", "enum: [soon, later]",
		"minimum: 0 }", "enum: [100, 2.0e2] }",
		"maximum: 20", "maximum: 1",
	).Replace(file(t, "every-kind"))
	if _, err := read(text); err != nil {
		t.Error(err)
	}
}

func TestWrongDefinitionsAreRefused(t *testing.T) {
	for _, change := range []struct{ name, old, now, place, what string }{
		{"a member nobody knows", "duration: P1D", "duration: P1D\n    color: red", "/steps/7/color", "does not allow"},
		{"a text that is a number", "version: 0.1.0", "version: 1", "/version", "does not allow"},
		{"a foreign member", "template: news", "template: news\n    when: 'true'", "/steps/8/when", "does not allow"},
		{"a step that is missing", "else: approve", "else: nobody", "/steps/1/else", "there is no step nobody"},
		{"a way back", "then: buy\n    else: approve", "then: ask\n    else: approve", "/steps/1/then", "leads back"},
		{"a way to itself", "else: approve", "else: cheap", "/steps/1/else", "leads back"},
		{"an ID that occurs twice", "id: pause", "id: arrived", "/steps/7/id", "same ID"},
		{"a step nobody reaches", "duration: P1D", "duration: P1D\n    next: end", "/steps/8", "no way leads"},
		{"a schema that is missing", "#/schemas/offer", "#/schemas/offers", "/steps/0/extraction_schema", "no offers"},
		{"a form that is missing", "review\" }\n    out", "view\" }\n    out", "/steps/2/form", "there is no view"},
		{"a template that is missing", "template: news", "template: old", "/steps/8/template", "there is no old"},
		{"a value that is missing", ", count: inputs.count }", " }", "/steps/5/values", "needs a value for count"},
		{"a value nobody needs", "values: {", "values: { a: inputs.order,", "/steps/5/values/a", "no place"},
		{"languages that differ", "{count} pieces are", "Some are", "/templates/ordered/en", "other languages"},
		{"a brace that is none", "Have a look at them.", "'{Have} a look'", "/templates/news/en", "a brace is only"},
		{"more than 90 days", "timeout: P30D", "timeout: P91D", "/steps/6/timeout", "90 days"},
		{"no time at all", "duration: P1D", "duration: PT0S", "/steps/7/duration", "90 days"},
		{"a reminder too late", "[P7D, P14D]", "[P7D, P9999999D]", "/steps/8/reminders/1", "90 days"},
		{"a reminder at the end", "[P7D, P14D]", "[P7D, P30D]", "/steps/8/reminders/1", "the deadline is over"},
		{"reminders without an end", "deadline: P30D", "rate_per_minute: 60", "/steps/8/reminders", "no end"},
		{"a record for another purpose", "member_task: { form", "member_task: { record_to: " + record + ", form",
			"/steps/8/member_task/record_to", "only for the purpose compliance-attestation"},
		{"a list of other values", "format: date", "enum: [soon, 3]",
			"/schemas/offer/properties/delivery/enum/1", "not of the type string"},
		{"a list with a fraction", "minimum: 0 }", "enum: [100, 2.5] }",
			"/schemas/offer/properties/price_cents/enum/1", "not of the type integer"},
		{"a range without values", "maximum: 20", "maximum: 0", "/inputs/count/minimum", "above the maximum"},
		{"a number as limit of a text", "maxLength: 500, title", "maximum: 500, title", "/inputs/wish/maximum",
			"only for numbers"},
		{"a limit of texts for a number", "maximum: 5 }", "maxLength: 5 }",
			"/forms/review/properties/rating/maxLength", "only for texts"},
		{"an end without a time", "    timeout: P2D\n", "", "/steps/2/else", "without a timeout"},
		{"a text that is free", "format: date", "pattern: '^a|b$'", "/schemas/offer/properties/delivery", "any text"},
		{"a pattern that is none", "^ORD-[0-9]{6}$", "^ORD-(", "/inputs/order/pattern", "missing"},
		{"a member that is missing", "[rating]", "[ratings]", "/forms/review/required", "there is no member ratings"},
		{"a member that is there twice", "[rating]", "[rating, rating]", "/forms/review/required", "twice"},
		{"no condition", "price_cents < 100000", "price_cents", "/steps/1/when", "not true or false"},
		{"a result of a later step", "steps.ask.output.price_cents <", "steps.approve.output.rating <",
			"/steps/1/when", "undefined field 'approve'"},
		{"a result that may be missing", "'count': inputs.count", "'by': steps.approve.outcome",
			"/steps/4/params", "ask has(steps.approve) first"},
		{"a remark in a condition", "steps.approve.outcome ==", "steps.approve.output.remark ==",
			"/steps/3/when", "free text"},
		{"a wish in an action", "{'order': inputs.order", "{'order': inputs.wish", "/steps/4/params", "free text"},
		{"a wish in a message", "{ order: inputs.order", "{ order: inputs.wish", "/steps/5/values/order", "free text"},
		{"a filter without its event", "event.order ==", "order ==", "/steps/6/filter", "undeclared reference"},
		{"nothing to show", "[inputs, ask]", "[inputs, cheap]", "/steps/2/shows", "no earlier step with an output"},
		{"a decision about the unseen", "[inputs, ask]", "[ask]", "/steps/2/decision/binds_to", "not see the inputs"},
		{"a preview of no action", "preview: buy", "preview: tell", "/steps/2/preview", "no later action"},
		{"a preview of the unknown", "'count': inputs.count",
			"'count': has(steps.approve) ? steps.approve.output.rating : 1", "/steps/2/preview", "'approve'"},
		{"nobody with other eyes", "{ group: purchasing }", "{ run_person: true }",
			"/steps/2/decision/four_eyes", "nobody can decide"},
	} {
		t.Run(change.name, func(t *testing.T) {
			text := file(t, "every-kind")
			if strings.Count(text, change.old) != 1 {
				t.Fatalf("%q does not occur once", change.old)
			}
			_, err := read(strings.Replace(text, change.old, change.now, 1))
			expect(t, err, change.place, change.what)
		})
	}
}

func TestTheWayDecidesWhatAStepCanRead(t *testing.T) {
	const text = `
name: two-ways
version: 1.0.0
purpose: act-on-behalf
steps:
  - { id: first, kind: task, title: Decide, assignee: { run_person: true }, timeout: P1D, else: last }
  - { id: after, kind: condition, when: steps.first.outcome == 'done', then: MORE, else: end }
  - { id: last, kind: condition, when: steps.first.outcome == 'done', then: end, else: end }`
	_, err := read(strings.Replace(text, "MORE", "end", 1))
	expect(t, err, "/steps/2/when", "undefined field 'first'")
	_, err = read(strings.Replace(text, "MORE", "last", 1))
	expect(t, err, "/steps/2/when", "ask has(steps.first) first")
}

func TestConditionsAreReady(t *testing.T) {
	read, err := read(file(t, "every-kind"))
	if err != nil {
		t.Fatal(err)
	}
	step, _ := read.Step("cheap")
	offer := map[string]any{"output": map[string]any{"price_cents": int64(500)}}
	holds, err := step.When.Holds(expressions.Values{expressions.Steps: map[string]any{"ask": offer}})
	if err != nil || !holds {
		t.Errorf("a cheap offer is not cheap: %v", err)
	}
}

func TestAfterAHandOverOnlyPeopleAct(t *testing.T) {
	text := file(t, "hand-over")
	_, err := read(strings.Replace(text, "assignee: { group: support-leads }", "assignee: { run_person: true }", 1))
	expect(t, err, "/steps/1", "only waits and tasks for groups")
	_, err = read(strings.Replace(text, "steps:", "inputs: { note: { type: boolean } }\nsteps:", 1))
	expect(t, err, "/inputs", "the event of the trigger")
	const wait = "  - { id: more, kind: wait, app: shop, event: e, timeout: P1D, filter: event.a == inputs.contact }"
	_, err = read(text + wait)
	expect(t, err, "/steps/2/filter", "ask has(inputs.contact) first")
}

// expect fails the test when the error does not name the problem.
func expect(t *testing.T, err error, place, what string) {
	t.Helper()
	problems, _ := err.(Problems)
	for _, problem := range problems {
		if problem.Place == place && strings.Contains(problem.What, what) {
			return
		}
	}
	t.Errorf("the error is %v; it does not say about %s: %s", err, place, what)
}
