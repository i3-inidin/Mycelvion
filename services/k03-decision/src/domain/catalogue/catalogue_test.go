// Tests of the catalogues the product brings.

package catalogue

import "testing"

func TestPurposes(t *testing.T) {
	catalogues, err := ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	purpose, known := catalogues.Purpose("answer-question")
	if !known || len(purpose.DataClasses) == 0 || !purpose.AgentsAllowed {
		t.Errorf("answer-question: %+v", purpose)
	}
	if tests, known := catalogues.Purpose("agent-test"); !known || tests.AgentsAllowed {
		t.Errorf("agent-test: %+v", tests)
	}
	for _, id := range []string{"system.halt-state", "system.agent-test", "just-because", ""} {
		if _, known := catalogues.Purpose(id); known {
			t.Errorf("%q is a purpose for decisions", id)
		}
	}
}

func TestPathDependsOnPurposeAndCaller(t *testing.T) {
	catalogues, err := ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ purpose, caller, path string }{
		{"answer-question", "k09", "f"},
		{"answer-question", "k12", "f"},
		{"answer-question", "k11", "h"},
		{"answer-question", "k19", "h"},
		{"act-on-behalf", "k09-connector-graph", "h"},
		{"act-on-behalf", "k10", "h"},
		{"ingest", "k09", "w"},
		{"personal-memory", "k12", "l"},
		{"personal-memory", "k09", "f"},
		{"operations", "k01", "f"},
		{"operations", "k07-workflow", "h"},
		{"operations", "k18", "w"},
		{"operations", "k14", "w"},
		{"operations", "k11", "h"},
		{"agent-test", "k10", "f"},
	} {
		purpose, _ := catalogues.Purpose(test.purpose)
		if path := purpose.Path(test.caller); path != test.path {
			t.Errorf("%s asks under %s: path %s, expected %s", test.caller, test.purpose, path, test.path)
		}
	}
}
