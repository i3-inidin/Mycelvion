// Tests of what people do with secrets (K18 LLD part 3, 4.1 and 4.2).

package secrets_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// between reports whether a time is some seconds from now, give or take a few.
func between(at wire.Timestamp, seconds int) bool {
	return time.Until(at.Time).Round(10*time.Second) == time.Duration(seconds)*time.Second
}

func TestANewValueTakesThePlaceOfTheOneBefore(t *testing.T) {
	unit := open(t)
	unit.has("first")
	made, err := unit.put("second", 3600)
	if err != nil {
		t.Fatal(err)
	}
	newest, before := made.Versions[0], made.Versions[1]
	if newest.Number != 2 || newest.State != secrets.Current || newest.CreatedBy != dora || newest.Reason != because ||
		newest.Evidence != unit.chain.entries[1].Evidence || made.Kind != "other" || made.Store != "wrapped" {
		t.Errorf("the new version %+v", made)
	}
	if before.State != secrets.Overlap || !between(before.ReadableUntil, 3600) || before.Reason != because {
		t.Errorf("the version before %+v", before)
	}
	unit.expect("entries", unit.chain.said(), "created 1", "rotated 2")
	unit.expect("news", unit.told(), "created 1", "rotated 2")
	if told := unit.store.news[1]; told.PreviousReadableUntil != before.ReadableUntil {
		t.Errorf("the holder is told %+v", told)
	}
	if entry := unit.chain.entries[1]; entry.ReasonHash != wire.SHA256([]byte(because)) {
		t.Errorf("entry %+v", entry)
	}
	unit.expect("values", []string{unit.read(0), unit.read(1), unit.read(2)}, "second", "first", "second")
}

func TestAnOlderOverlapKeepsItsEnd(t *testing.T) {
	unit := open(t)
	for _, overlap := range []int{0, 7200, 60} {
		if _, err := unit.put("a value", overlap); err != nil {
			t.Fatal(err)
		}
	}
	kept := unit.store.kept[models]
	if !between(kept[1].ReadableUntil, 60) || !between(kept[2].ReadableUntil, 7200) {
		t.Errorf("readable until %s and %s", kept[1].ReadableUntil, kept[2].ReadableUntil)
	}
}

func TestNoOlderValueTakesThePlaceOfADestroyedOne(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	left, err := unit.Destroy(t.Context(), models, []int{2}, leaked, justNow(emil))
	if err != nil {
		t.Fatal(err)
	}
	gone := left.Versions[0]
	if gone.State != secrets.Destroyed || gone.DestroyedBy != emil || gone.DestructionReason != leaked ||
		gone.Destroyed.IsZero() || gone.Reason != because {
		t.Errorf("destroyed %+v", gone)
	}
	unit.expect("states", unit.states(), "2 destroyed", "1 overlap")
	unit.expect("values", []string{unit.read(0), unit.read(1), unit.read(2)},
		"k18.invalid.not_found", "first", "k18.invalid.not_found")
	unit.has("third")
	unit.expect("states", unit.states(), "3 current", "2 destroyed", "1 overlap")
	unit.expect("news", unit.told(), "created 1", "rotated 2", "destroyed 2", "created 3")
	if entry := unit.chain.entries[2]; entry.ReasonHash != wire.SHA256([]byte(leaked)) {
		t.Errorf("entry %+v", entry)
	}
}

func TestAWholeSecretIsDestroyedOnce(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	for range 2 {
		left, err := unit.Destroy(t.Context(), models, nil, leaked, justNow(dora))
		if err != nil || len(left.Versions) != 2 || left.Versions[1].DestructionReason != leaked {
			t.Fatalf("left %+v, %v", left, err)
		}
	}
	unit.expect("states", unit.states(), "2 destroyed", "1 destroyed")
	unit.expect("entries", unit.chain.said(), "created 1", "rotated 2", "destroyed 2", "destroyed 1")
}

func TestWhatDoesNotExistIsNotDestroyed(t *testing.T) {
	unit := open(t)
	unit.has("first")
	other := secrets.Secret{Owner: holder, Name: "another"}
	for name, attempt := range map[string]func() error{
		"another secret": func() error {
			_, err := unit.Destroy(t.Context(), other, nil, leaked, justNow(dora))
			return err
		},
		"another version": func() error {
			_, err := unit.Destroy(t.Context(), models, []int{1, 7}, leaked, justNow(dora))
			return err
		},
		"nothing to see": func() error {
			_, err := unit.Get(t.Context(), other)
			return err
		},
	} {
		if code := codeOf(attempt()); code != "k18.invalid.not_found" {
			t.Errorf("%s: %s", name, code)
		}
	}
	unit.expect("states", unit.states(), "1 current")
}

func TestOnlyWhoHasJustSignedInChangesSomething(t *testing.T) {
	unit := open(t)
	unit.has("first")
	tired := secrets.Administrator{Person: dora, SignedIn: time.Now().Add(-6 * time.Minute)}
	_, put := unit.Put(t.Context(), models, secrets.NewVersion{Value: "second", Reason: because}, tired)
	_, destroyed := unit.Destroy(t.Context(), models, nil, leaked, tired)
	for _, err := range []error{put, destroyed} {
		refused, known := problem.As(err)
		if !known || refused.Code != "k18.forbidden.sign_in_age" || refused.Evidence == nil {
			t.Errorf("with an old sign-in: %v", err)
		}
	}
	unit.expect("entries", unit.chain.said(), "created 1", "refused sign_in_age", "refused sign_in_age")
	unit.expect("states", unit.states(), "1 current")
}

func TestACredentialThatHasExpiredIsRefused(t *testing.T) {
	unit := open(t)
	wanted := secrets.NewVersion{
		Kind: "token", Value: "first", Reason: because, Expires: wire.At(time.Now().Add(-time.Hour)),
	}
	if _, err := unit.Put(t.Context(), models, wanted, justNow(dora)); codeOf(err) != "k18.invalid.request" {
		t.Errorf("a credential that has expired: %v", err)
	}
	wanted.Expires = wire.At(time.Now().Add(time.Hour))
	if _, err := unit.Put(t.Context(), models, wanted, justNow(dora)); err != nil {
		t.Errorf("a credential that expires in an hour: %v", err)
	}
	if given, err := unit.Read(t.Context(), holder, models, 0); err != nil || given.Expires != wanted.Expires {
		t.Errorf("the holder gets %+v, %v", given, err)
	}
	unit.expect("entries", unit.chain.said(), "created 1", "read 1")
}

func TestAValueInAnotherFieldIsFound(t *testing.T) {
	key := strings.Repeat("0a", 16)
	for name, each := range map[string]struct {
		secret, value, reason, field string
	}{
		"nowhere else":                  {"models", key, because, ""},
		"as the name":                   {key, key, because, "name"},
		"in the name, in capitals":      {"key-" + key, strings.ToUpper(key), because, "name"},
		"in the reason":                 {"models", key, "replaces " + key + " after a leak", "reason"},
		"in the reason, with a newline": {"models", key + "\n", "the new key is " + key, "reason"},
		"in the reason, on two lines":   {"models", "line\r\nafter line", "it is Line\nafter line, I think", "reason"},
		"only spaces":                   {"models", "  ", because, ""},
	} {
		wanted := secrets.NewVersion{Value: each.value, Reason: each.reason}
		if field := wanted.Misplaced(secrets.Secret{Owner: holder, Name: each.secret}); field != each.field {
			t.Errorf("%s: %q and not %q", name, field, each.field)
		}
	}
}

func TestNobodyReplacesAValueThatTheyHaveNotSeen(t *testing.T) {
	unit := open(t)
	put := func(value string, seen int) string {
		wanted := secrets.NewVersion{
			Kind: "other", Value: value, Overlap: secrets.StandardOverlap, Reason: because, BasedOn: &seen,
		}
		if _, err := unit.Put(t.Context(), models, wanted, justNow(dora)); err != nil {
			return codeOf(err)
		}
		return "stored"
	}
	const changed = "k18.conflict.changed_meanwhile"
	unit.expect("a new secret", []string{put("first", 1), put("first", 0), put("first", 0)},
		changed, "stored", changed)
	unit.expect("one after the other", []string{put("second", 1), put("third", 1)}, "stored", changed)
	unit.expect("states", unit.states(), "2 current", "1 overlap")
	// The page still shows the version that was destroyed after a leak, and not one of the overlap.
	if _, err := unit.Destroy(t.Context(), models, []int{2}, leaked, justNow(emil)); err != nil {
		t.Fatal(err)
	}
	unit.expect("after a leak", []string{put("second", 2), put("second", 1), put("third", 0)},
		changed, changed, "stored")
	unit.expect("values", []string{unit.read(0), unit.read(1), unit.read(2)},
		"third", "first", "k18.invalid.not_found")
	// Whoever does not say what they have seen replaces whatever there is.
	unit.has("fourth")
	unit.expect("news", unit.told(), "created 1", "rotated 2", "destroyed 2", "created 3", "rotated 4")
}

func TestAnErrorChangesNothing(t *testing.T) {
	unit := open(t)
	unit.has("first")
	attempts := func(what string) {
		t.Helper()
		_, put := unit.put("second", 0)
		_, destroyed := unit.Destroy(t.Context(), models, nil, leaked, justNow(dora))
		if !errors.Is(put, errLost) || !errors.Is(destroyed, errLost) {
			t.Errorf("without %s: %v and %v", what, put, destroyed)
		}
		unit.expect("states without "+what, unit.states(), "1 current")
	}
	unit.seals.missing = true
	attempts("keys")
	unit.expect("entries without keys", unit.chain.said(), "created 1")
	unit.seals.missing, unit.chain.silent = false, true
	attempts("the evidence chain")
	unit.chain.silent, unit.store.failing = false, true
	attempts("the database")
	unit.store.failing = false
	// Entries whose version was never stored prove nothing; the next value gets the number.
	unit.has("second")
	made, last := unit.store.kept[models][0], unit.chain.entries[len(unit.chain.entries)-1]
	if made.Number != 2 || made.Evidence != last.Evidence {
		t.Errorf("version %+v, last entry %+v", made, last)
	}
	unit.expect("news", unit.told(), "created 1", "rotated 2")
}

func TestAListHasNeitherValuesNorReasons(t *testing.T) {
	unit := open(t)
	unit.has("first")
	mail, wanted := secrets.Secret{Owner: "k01-front", Name: "mail"}, secrets.NewVersion{Value: "a", Reason: because}
	if _, err := unit.Put(t.Context(), mail, wanted, justNow(dora)); err != nil {
		t.Fatal(err)
	}
	for owner, expected := range map[string][]string{
		"": {mail.ID(), models.ID()}, holder: {models.ID()}, "k11": nil,
	} {
		found, err := unit.List(t.Context(), owner)
		var names []string
		for _, one := range found {
			names = append(names, one.ID())
			if one.Versions[0].Reason != "" {
				t.Errorf("%s has a reason: %+v", one.ID(), one.Versions[0])
			}
		}
		if err != nil || !slices.Equal(names, expected) {
			t.Errorf("secrets of %q: %q, %v", owner, names, err)
		}
	}
	if found, err := unit.Get(t.Context(), models); err != nil || found.Versions[0].Reason != because {
		t.Errorf("one secret: %+v, %v", found, err)
	}
}
