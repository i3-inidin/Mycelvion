// Tests of the rule of two: every mark with every profile, and what content does.

package marks_test

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// all are the three marks.
var all = []marks.Mark{marks.Untrusted, marks.Sensitive, marks.External}

// profile returns a profile, or ends the test.
func profile(t *testing.T, allowed ...marks.Mark) marks.Profile {
	t.Helper()
	names := make([]string, len(allowed))
	for index, mark := range allowed {
		names[index] = string(mark)
	}
	made, err := marks.NewProfile(names)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestASessionNeverHasTheThirdMark(t *testing.T) {
	for _, missing := range all {
		others := slices.DeleteFunc(slices.Clone(all), func(mark marks.Mark) bool { return mark == missing })
		allowed := profile(t, others...)
		now, err := allowed.Add(marks.Set{}, others...)
		if err != nil {
			t.Fatalf("%v: %v", others, err)
		}
		after, err := allowed.Add(now, missing)
		var refusal *marks.Refusal
		if !errors.As(err, &refusal) || refusal.Mark != missing || after != now {
			t.Errorf("%s after %v: %+v, %v", missing, others, after, err)
		}
		if !slices.Equal(now.List(), others) || now.Has(missing) || allowed.Allows(missing) {
			t.Errorf("%v became %+v", others, now)
		}
	}
}

func TestWhatFitsOnlyInPartDoesNotHappen(t *testing.T) {
	now := marks.Set{External: true}
	after, err := profile(t, marks.External, marks.Untrusted).Add(now, marks.Untrusted, marks.Sensitive)
	if err == nil || after != now {
		t.Errorf("%+v, %v", after, err)
	}
	if after, err = profile(t).Add(marks.Set{}); err != nil || after != (marks.Set{}) {
		t.Errorf("nothing at all: %+v, %v", after, err)
	}
}

func TestSomeProfilesAreNone(t *testing.T) {
	for _, names := range [][]string{
		{"untrusted_input", "sensitive_data", "external_effect"},
		{"untrusted_input", "untrusted_input"},
		{"everything"},
		{""},
	} {
		if _, err := marks.NewProfile(names); !errors.Is(err, marks.ErrProfile) {
			t.Errorf("%q: %v", names, err)
		}
	}
}

func TestMarksLookAsTheContractsSay(t *testing.T) {
	set := marks.Set{}.With(marks.Untrusted).With(marks.External).With("unknown")
	if header := set.Header(); header != "ui=1; sd=0; ee=1" {
		t.Error(header)
	}
	if entry := set.Entry(); entry != "ui=1;sd=0;ee=1" {
		t.Error(entry)
	}
	text, err := json.Marshal(set)
	if err != nil || string(text) != `{"untrusted_input":true,"sensitive_data":false,"external_effect":true}` {
		t.Errorf("%s, %v", text, err)
	}
	if set.Has("unknown") {
		t.Error("a mark that does not exist is on")
	}
}

// classes are those that the product ships, in their order.
type classes []string

// Class implements marks.Classes.
func (c classes) Class(id string) (catalogue.Class, bool) {
	rank := slices.Index(c, id)
	return catalogue.Class{ID: id, Rank: rank}, rank >= 0
}

var shipped = classes{"public", "internal", "confidential", "restricted", "personal-special"}

func TestContentComesInWithItsMarks(t *testing.T) {
	both := []marks.Mark{marks.Untrusted, marks.Sensitive}
	mixed := []marks.Content{
		{Class: "internal"}, {Class: "public", Outside: true}, {Class: "restricted"}, {Class: "confidential"},
		{Class: "confidential", Outside: true}, {Class: "secret"}, {},
	}
	for _, test := range []struct {
		name    string
		allowed []marks.Mark
		limit   string
		before  marks.State
		kept    []int
		after   marks.State
	}{
		{"all that the step covers", both, "confidential", marks.State{}, []int{0, 1, 3, 4},
			marks.State{Marks: marks.Set{Untrusted: true, Sensitive: true}, Class: "confidential"}},
		{"nothing from outside", both[1:], "restricted", marks.State{}, []int{0, 2, 3},
			marks.State{Marks: marks.Set{Sensitive: true}, Class: "restricted"}},
		{"nothing sensitive", both[:1], "restricted", marks.State{}, []int{0, 1},
			marks.State{Marks: marks.Set{Untrusted: true}, Class: "internal"}},
		{"no mark at all", nil, "personal-special", marks.State{}, []int{0}, marks.State{Class: "internal"}},
		{"what was read stays", nil, "public", marks.State{Marks: marks.Set{Sensitive: true}, Class: "restricted"},
			[]int{}, marks.State{Marks: marks.Set{Sensitive: true}, Class: "restricted"}},
		{"a step of an unknown class", both, "secret", marks.State{}, []int{}, marks.State{}},
	} {
		reach := marks.Reach{Profile: profile(t, test.allowed...), Classes: shipped, Limit: test.limit}
		kept, after := reach.Sift(test.before, mixed)
		if !slices.Equal(kept, test.kept) || after != test.after {
			t.Errorf("%s: %v and %+v", test.name, kept, after)
		}
	}
}

func TestWhyContentStaysOut(t *testing.T) {
	reach := marks.Reach{Profile: profile(t, marks.Sensitive), Classes: shipped, Limit: "confidential"}
	now := marks.State{Class: "internal"}
	after, err := reach.Take(now, marks.Content{Class: "public", Outside: true})
	refusal, refused := errors.AsType[*marks.Refusal](err)
	if !refused || refusal.Mark != marks.Untrusted || after != now {
		t.Errorf("from outside: %+v, %v", after, err)
	}
	after, err = reach.Take(now, marks.Content{Class: "restricted"})
	if !errors.Is(err, marks.ErrClass) || after != now {
		t.Errorf("more than the step may read: %+v, %v", after, err)
	}
}

func TestClassesHaveAnOrder(t *testing.T) {
	for _, test := range []struct {
		class, other string
		holds        bool
	}{
		{"restricted", "restricted", true}, {"restricted", "internal", true}, {"internal", "restricted", false},
		{"public", "", true}, {"secret", "", false}, {"secret", "public", false}, {"public", "secret", false},
		{"", "", false},
	} {
		if got := marks.AtLeast(shipped, test.class, test.other); got != test.holds {
			t.Errorf("%q against %q: %v", test.class, test.other, got)
		}
	}
}
