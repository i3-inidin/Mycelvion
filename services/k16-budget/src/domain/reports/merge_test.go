package reports

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

// used is usage of people for so many cents, with one call.
func used(cents int64, people string, groups ...string) Part {
	return Part{Groups: groups, People: strings.Fields(people), Sum: Sum{Cost: money.Cents(cents), Calls: 1}}
}

// merged writes the cents of the rows by group and of the rest in one line. A row needs three people.
func merged(parts ...Part) string {
	sums, rest := merge(parts, func(part Part) []string { return part.Groups }, 3)
	var line []string
	for _, key := range slices.Sorted(maps.Keys(sums)) {
		line = append(line, fmt.Sprintf("%s %d", key, sums[key].Cost/money.Cents(1)))
	}
	if rest != nil {
		line = append(line, fmt.Sprintf("%s %d", Other, rest.Cost/money.Cents(1)))
	}
	return strings.Join(line, ", ")
}

// No row has fewer than three people behind it, unless it has none or is the sum of everything.
func TestNoRowShowsSinglePeople(t *testing.T) {
	for name, test := range map[string]struct {
		wanted string
		parts  []Part
	}{
		"enough people":       {"x 5, y 7", []Part{used(5, "a b c", "x"), used(7, "d e f g", "y")}},
		"enough in two parts": {"x 6", []Part{used(5, "a b", "x"), used(1, "b c", "x")}},
		"two rows with enough only together": {
			"z 9, other 12", []Part{used(5, "a b", "x"), used(7, "c", "y"), used(9, "d e f", "z")},
		},
		"one row with too few, so the cheapest joins it": {
			"y 9, other 12", []Part{used(5, "a", "x"), used(9, "b c d", "y"), used(7, "b c d", "z")},
		},
		"a service, which is nobody": {
			"x 5, y 9, other 1", []Part{used(5, "", "x"), used(9, "b c d", "y"), used(1, "")},
		},
		"a service that would hide nobody": {
			"x 5, other 10", []Part{used(5, "", "x"), used(9, "b c d", "y"), used(1, "a")},
		},
		"too few in all rows together": {
			"other 15", []Part{used(5, "", "x"), used(9, "a b", "y"), used(1, "a")},
		},
		"nothing at all": {"", nil},
	} {
		if found := merged(test.parts...); found != test.wanted {
			t.Errorf("%s: %q instead of %q", name, found, test.wanted)
		}
	}
}

// Somebody in two groups counts in both, but in the rest only once and only when neither is shown.
func TestSomebodyInTwoGroups(t *testing.T) {
	for wanted, parts := range map[string][]Part{
		"x 12, y 5": {used(5, "a b c", "x", "y"), used(7, "a b c", "x")},
		"x 12, z 9": {used(5, "a b", "x", "y"), used(7, "c", "x"), used(9, "d e f", "z")},
		"other 14":  {used(5, "a b", "x", "y"), used(9, "d e f", "z")},
	} {
		if found := merged(parts...); found != wanted {
			t.Errorf("%q instead of %q", found, wanted)
		}
	}
}
