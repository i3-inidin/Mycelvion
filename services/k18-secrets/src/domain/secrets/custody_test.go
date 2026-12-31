// Tests of who gets a value, and for how long (K18 LLD part 3, 3).

package secrets_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

func TestTheHolderGetsItsValue(t *testing.T) {
	unit := open(t)
	unit.has("first")
	given, err := unit.Read(t.Context(), holder, models, 0)
	if err != nil {
		t.Fatal(err)
	}
	if *given != (secrets.Value{
		Ref: "secret/k10-adapter/models@1", Kind: "other", Value: "first", CacheTime: 3600,
	}) {
		t.Errorf("the holder gets %+v", given)
	}
	if last := unit.chain.entries[1]; last.Change != secrets.Reading || last.Reader != holder || last.Version != 1 {
		t.Errorf("entry %+v", last)
	}
	if unit.store.kept[models][0].LastRead.IsZero() {
		t.Error("nobody sees that the value was read")
	}
}

func TestAStrangerLearnsNothing(t *testing.T) {
	const stranger = "k09-connector-files"
	unit := open(t)
	unit.has("first")
	for _, name := range []string{"models", "unknown"} {
		_, err := unit.Read(t.Context(), stranger, secrets.Secret{Owner: holder, Name: name}, 0)
		refused, known := problem.As(err)
		if !known || refused.Code != "k18.invalid.not_found" || refused.Evidence == nil {
			t.Errorf("a stranger asks for %s: %v", name, err)
		}
		last := unit.chain.entries[len(unit.chain.entries)-1]
		if last.Refusal != secrets.NotOwner || last.Reader != stranger || last.Name != name {
			t.Errorf("entry %+v", last)
		}
	}
	unit.expect("entries", unit.chain.said(), "created 1", "refused not_owner", "refused not_owner")
}

func TestAnOverlapEndsForTheHolder(t *testing.T) {
	unit := open(t)
	unit.has("first")
	if _, err := unit.put("second", 90); err != nil {
		t.Fatal(err)
	}
	given, err := unit.Read(t.Context(), holder, models, 1)
	if err != nil || given.Value != "first" || given.CacheTime > 90 || given.CacheTime < 60 {
		t.Errorf("in the overlap: %+v, %v", given, err)
	}
	if _, err := unit.put("third", 0); err != nil {
		t.Fatal(err)
	}
	// The value is still there until the overlap has its entry, but nobody gets it.
	unit.expect("states", unit.states(), "3 current", "2 overlap", "1 overlap")
	unit.expect("values", []string{unit.read(2), unit.read(1)}, "k18.invalid.not_found", "first")
}

func TestWithoutProofOrKeysNobodyGetsAValue(t *testing.T) {
	unit := open(t)
	unit.has("first")
	for _, missing := range []*bool{&unit.chain.silent, &unit.seals.missing, &unit.store.failing} {
		*missing = true
		if given, err := unit.Read(t.Context(), holder, models, 0); given != nil || !errors.Is(err, errLost) {
			t.Errorf("the holder gets %+v, %v", given, err)
		}
		*missing = false
	}
	if !unit.store.kept[models][0].LastRead.IsZero() {
		t.Error("a value that nobody got counts as read")
	}
}
