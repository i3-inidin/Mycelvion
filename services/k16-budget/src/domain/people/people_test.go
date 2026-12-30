package people_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
)

func TestFiguresNeedEnoughPeople(t *testing.T) {
	for count, shown := range map[int]bool{0: true, 1: false, 4: false, 5: true, 6: true} {
		if people.Least(5).Shows(count) != shown {
			t.Errorf("with %d people it is not %t", count, shown)
		}
	}
}

// An erased person was a person; a service or an agent never was.
func TestWhoIsAPerson(t *testing.T) {
	for principal, person := range map[wire.Pseudonym]bool{
		"p-anna": true, people.Erased: true, "s-k09": false, "sa-offers": false, "a-offers": false,
	} {
		if people.IsBehind(principal) != person {
			t.Errorf("%q is a person: %t", principal, !person)
		}
	}
}

// Only people are remembered, each once, and not more than a figure needs.
func TestPeopleBehindAFigure(t *testing.T) {
	var known []string
	for _, principal := range []wire.Pseudonym{"p-anna", "s-k09", "p-anna", "sa-offers", "p-ben", "p-cleo", "p-dora"} {
		known = people.Least(3).With(known, principal)
	}
	if !slices.Equal(known, []string{"p-anna", "p-ben", "p-cleo"}) {
		t.Errorf("known are %v", known)
	}
}
