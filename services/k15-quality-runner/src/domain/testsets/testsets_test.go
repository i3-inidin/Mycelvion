package testsets_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// vacation is a case with an answer that a stranger must not get.
func vacation() testsets.Case {
	return testsets.Case{
		Name: "vacation", Class: testsets.Simple, Person: "employee", Question: "How many days?",
		Expect: testsets.Expected{
			Claims: []testsets.Claim{{Says: []string{"28 days"}, Cites: []string{"Handbook"}}},
			Never:  []string{"30 days"},
		},
		HiddenFrom: []string{"stranger"},
	}
}

func TestEveryPersonOfACaseAsks(t *testing.T) {
	pay := testsets.Case{Name: "pay", Person: "clerk", Expect: testsets.Expected{Abstains: []string{"no_evidence"}}}
	set := testsets.Set{Name: "handbook", Cases: []testsets.Case{vacation(), pay}}
	var asked []string
	for _, each := range set.Questions() {
		line := each.Case.Name + " " + each.Person
		if each.Hidden {
			line += " hidden"
		}
		asked = append(asked, line)
	}
	if !slices.Equal(asked, []string{"vacation employee", "vacation stranger hidden", "pay clerk"}) {
		t.Errorf("asked %q", asked)
	}
	if people := set.People(); !slices.Equal(people, []string{"clerk", "employee", "stranger"}) {
		t.Errorf("people %q", people)
	}
}

func TestACaseIsAnotherOneWhenItSaysSomethingElse(t *testing.T) {
	changed := vacation()
	changed.Expect.Never = nil
	first, errFirst := vacation().Content()
	again, errAgain := vacation().Content()
	other, errOther := changed.Content()
	if errFirst != nil || errAgain != nil || errOther != nil || first != again || first == other {
		t.Errorf("%s, %s and %s (%v, %v, %v)", first, again, other, errFirst, errAgain, errOther)
	}
}

func TestSetsThatCannotWorkAreRefused(t *testing.T) {
	good := testsets.Set{Name: "handbook", Cases: []testsets.Case{vacation()}}
	own, empty, forbidden := vacation(), vacation(), vacation()
	own.HiddenFrom = []string{"stranger", "employee"}
	empty.Expect.Claims[0].Says = []string{"28 days", "–"}
	forbidden.Expect.Never = []string{"..."}
	for name, one := range map[string]struct {
		sets  []testsets.Set
		fault string
	}{
		"a good one":              {[]testsets.Set{good}, ""},
		"two with one name":       {[]testsets.Set{good, good}, "two test sets"},
		"two cases with one name": {[]testsets.Set{{Cases: []testsets.Case{vacation(), vacation()}}}, "two cases"},
		"an answer that is hidden from the one who shall get it": {
			[]testsets.Set{{Cases: []testsets.Case{own}}}, "hidden from employee",
		},
		"a phrase without words":           {[]testsets.Set{{Cases: []testsets.Case{empty}}}, "no word"},
		"a forbidden phrase without words": {[]testsets.Set{{Cases: []testsets.Case{forbidden}}}, "no word"},
	} {
		err := testsets.Check(one.sets)
		if (one.fault == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), one.fault) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyWordsAndNumbersAreCompared(t *testing.T) {
	text := testsets.Words("Every employee has **28 Days**, since 2014 (§ 3).")
	for phrase, found := range map[string]bool{
		"28 days": true, "days, since": true, "2014": true, "14": false, "8 days": false, "Employee has": true,
	} {
		if strings.Contains(text, testsets.Words(phrase)) != found {
			t.Errorf("%q is found in %q: %t", phrase, text, !found)
		}
	}
}
