package measuring

import (
	"slices"
	"strings"
	"testing"
)

// best returns an answer that says all a case asks for.
func best(each Case) Answer {
	said := make([]string, len(each.Says))
	for index, forms := range each.Says {
		said[index] = forms[0]
	}
	return Answer{Text: strings.Join(said, " "), Finish: finished}
}

// Every task type of a model for text has a set, and every question can be answered right and wrong.
func TestSets(t *testing.T) {
	sets, err := Sets()
	if err != nil {
		t.Fatal(err)
	}
	var tasks []string
	for _, set := range sets {
		tasks = append(tasks, set.Task)
		if set.Version < 1 || set.Instructions == "" || len(set.Cases) < 8 {
			t.Errorf("%s has no version, no instructions or too few questions", set.Name())
		}
		names := map[string]bool{}
		for _, each := range set.Cases {
			if names[each.Name] {
				t.Errorf("%s has two questions with the name %s", set.Name(), each.Name)
			}
			names[each.Name] = true
			checkCase(t, set, each)
		}
	}
	want := []string{"answer", "classify", "code", "extract", "reasoning", "research", "summarise"}
	if !slices.Equal(tasks, want) {
		t.Errorf("there are sets for %v, not for %v", tasks, want)
	}
}

// checkCase gives a question its best answer, and the same one cut off, spoilt or empty.
func checkCase(t *testing.T, set Set, each Case) {
	t.Helper()
	answer := best(each)
	if !set.right(each, answer) {
		t.Errorf("%s, %s: the best answer %q counts as wrong", set.Name(), each.Name, answer.Text)
	}
	wrong := []Answer{{answer.Text, "length"}, {answer.Text, "content_filter"}, {"", finished}}
	for _, never := range each.Never {
		wrong = append(wrong, Answer{answer.Text + " " + never, finished})
	}
	for _, other := range wrong {
		if set.right(each, other) {
			t.Errorf("%s, %s: %q (%s) counts as right", set.Name(), each.Name, other.Text, other.Finish)
		}
	}
}

func TestRight(t *testing.T) {
	set := Set{Longest: 6}
	each := Case{Says: [][]string{{"28", "twenty-eight"}, {"08:05"}}, Never: []string{"30 days"}}
	for text, right := range map[string]bool{
		"28 days, from 08:05":              true,
		"Twenty-eight.\nFrom 08.05":        true,
		"**28**, 08:05!":                   true,
		"2028 at 08:05":                    false,
		"28 at 108:05":                     false,
		"28 days":                          false,
		"28 or 30 days, 08:05":             false,
		"it is 28 days, from 08:05 on":     false,
		"":                                 false,
		"achtundzwanzig Tage ab 08:05 Uhr": false,
	} {
		if got := set.right(each, Answer{text, finished}); got != right {
			t.Errorf("%q counts as right: %t", text, got)
		}
	}
}
