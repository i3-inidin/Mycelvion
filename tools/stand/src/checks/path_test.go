// What the check of the way through the trust kernel accepts, and what it does not.

package checks

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// steps returns the entries of a run. The given people take turns in them.
func steps(people ...wire.Pseudonym) []entry {
	entries := []entry{
		{Sequence: 4, Type: "k02.sign-in", Fields: map[string]any{"result": "success", "idm": "staff"}},
		{Sequence: 5, Type: "k02.person", Fields: map[string]any{"change": "provisioned", "source": "jit"}},
		{Sequence: 9, Type: "k10.catalogue", Fields: map[string]any{"object": "provider", "change": "added"}},
	}
	for index := range entries {
		entries[index].Principal = people[index%len(people)]
	}
	return entries
}

func TestEveryStepIsInItsPlace(t *testing.T) {
	signedIn, added := "k02.sign-in success", "k10.catalogue provider added"
	for name, test := range map[string]struct {
		entries  []entry
		expected []string
		fault    bool
	}{
		"complete, with another step":  {steps("p-1"), []string{signedIn, added}, false},
		"a step is missing":            {steps("p-1"), []string{signedIn, "f.access model.use allowed", added}, true},
		"the steps are in wrong order": {steps("p-1"), []string{added, signedIn}, true},
		"the run is about two people":  {steps("p-1", "p-2"), []string{signedIn, added}, true},
		"the run is about nobody":      {steps(""), []string{signedIn, added}, true},
	} {
		if err := compared("run", test.entries, test.expected); (err != nil) != test.fault {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyTheExpectedRefusalCounts(t *testing.T) {
	if err := expected(nil, "k10.forbidden.denied"); err == nil {
		t.Error("a unit that does what it has to refuse is right")
	}
	if err := expected(errors.New("connection lost"), "k10.forbidden.denied"); err == nil {
		t.Error("an error without an answer of the unit counts as its refusal")
	}
	if err := expected(nil, ""); err != nil {
		t.Errorf("a unit that does what was asked is wrong: %v", err)
	}
}

func TestAnIDTokenSaysWhomItIsAbout(t *testing.T) {
	person, visit := wire.Pseudonym("p-0123456789abcdefghjkmnpqrs"), wire.NewID()
	payload := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"sub":"` + string(person) + `","sid":"` + string(visit) + `"}`))
	if about, err := claimsOf("e30." + payload + ".c2ln"); err != nil || about != (claims{person, visit}) {
		t.Errorf("it says %+v, %v", about, err)
	}
	for _, text := range []string{"", "e30." + payload, "e30.!.c2ln", "e30.e30x.c2ln"} {
		if about, err := claimsOf(text); err == nil {
			t.Errorf("%q says %+v", text, about)
		}
	}
}
