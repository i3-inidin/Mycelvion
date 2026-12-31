// Tests of the evidence chain as the authority, and of what the time brings (K18 LLD part 3, 4.3).

package secrets_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// compare compares the database with the evidence chain.
func (u *unit) compare() {
	u.t.Helper()
	if err := u.Compare(u.t.Context()); err != nil {
		u.t.Fatal(err)
	}
}

func TestADestructionThatWasNotStoredTakesEffect(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	unit.store.failing = true
	if _, err := unit.Destroy(t.Context(), models, []int{2}, leaked, justNow(dora)); !errors.Is(err, errLost) {
		t.Fatal(err)
	}
	unit.store.failing = false
	unit.compare()
	unit.expect("states", unit.states(), "2 destroyed", "1 overlap")
	unit.expect("news", unit.told(), "created 1", "rotated 2", "destroyed 2")
	gone, proof := unit.store.kept[models][0], unit.chain.entries[2]
	if gone.DestroyedBy != dora || gone.Destroyed != proof.Time || gone.WhyDestroyed.Hash != proof.ReasonHash {
		t.Errorf("destroyed %+v", gone)
	}
	if shown, err := unit.Get(t.Context(), models); err != nil || shown.Versions[0].DestructionReason != "" {
		t.Errorf("shown as %+v, %v", shown, err)
	}
	unit.compare()
	unit.expect("news after another comparison", unit.told(), "created 1", "rotated 2", "destroyed 2")
}

func TestARestoreBringsNoDestroyedValueBack(t *testing.T) {
	unit := open(t)
	unit.has("first")
	backup, compared := maps.Clone(unit.store.kept), unit.store.compared
	unit.has("second")
	if _, err := unit.Destroy(t.Context(), models, nil, leaked, justNow(dora)); err != nil {
		t.Fatal(err)
	}
	unit.store.kept, unit.store.compared = backup, compared
	unit.compare()
	// The second value is lost, and the first one has not come back.
	unit.expect("states", unit.states(), "1 destroyed")
	unit.has("third")
	unit.compare()
	unit.expect("states with the same number again", unit.states(), "2 current", "1 destroyed")
	if value := unit.read(0); value != "third" {
		t.Errorf("the holder gets %s", value)
	}
	unit.store.failing = true
	if _, err := unit.Destroy(t.Context(), models, nil, leaked, justNow(dora)); !errors.Is(err, errLost) {
		t.Fatal(err)
	}
	unit.store.failing = false
	unit.compare()
	unit.expect("states after another destruction", unit.states(), "2 destroyed", "1 destroyed")
}

// The number of the destruction is lower than that of the version, because numbers begin again.
func TestADestructionInANewEpochCounts(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	unit.chain.lose()
	unit.store.failing = true
	if _, err := unit.Destroy(t.Context(), models, []int{2}, leaked, justNow(dora)); !errors.Is(err, errLost) {
		t.Fatal(err)
	}
	unit.store.failing = false
	unit.compare()
	unit.expect("states", unit.states(), "2 destroyed", "1 overlap")
}

// A comparison looks back an hour, so it does not meet the creation of a version that is older.
func TestAnOldVersionIsDestroyed(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	unit.chain.entries[0].Time = wire.At(time.Now().Add(-2 * time.Hour))
	unit.compare()
	unit.store.failing = true
	if _, err := unit.Destroy(t.Context(), models, []int{1}, leaked, justNow(dora)); !errors.Is(err, errLost) {
		t.Fatal(err)
	}
	unit.store.failing = false
	unit.compare()
	unit.expect("states", unit.states(), "2 current", "1 destroyed")
}

// After a restore a new value gets a number that the chain calls destroyed, while a comparison reads there.
func TestAValueThatIsStoredDuringAComparisonStays(t *testing.T) {
	unit := open(t)
	if _, err := unit.put("lost", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := unit.Destroy(t.Context(), models, nil, leaked, justNow(dora)); err != nil {
		t.Fatal(err)
	}
	unit.store.kept, unit.store.compared = map[secrets.Secret][]secrets.Version{}, time.Time{}
	unit.chain.meanwhile = func() { unit.has("new") }
	unit.compare()
	unit.chain.meanwhile = nil
	unit.compare()
	unit.expect("states", unit.states(), "1 current")
}

func TestTheNextComparisonGoesOnFromTheLast(t *testing.T) {
	unit := open(t)
	unit.has("first")
	unit.compare()
	if last := unit.chain.entries[0].Time; !unit.store.compared.Equal(last.Time) {
		t.Errorf("compared until %s, the last entry is of %s", unit.store.compared, last)
	}
	// An entry that is older than everything a comparison looks at has no effect any more.
	unit.chain.entries = append(unit.chain.entries, secrets.Proven{
		Entry:    secrets.Entry{Secret: models, Version: 1, Change: secrets.Destruction},
		Time:     wire.At(time.Now().Add(-2 * time.Hour)),
		Evidence: wire.EvidenceRef{Sequence: 2},
	})
	unit.compare()
	unit.expect("states", unit.states(), "1 current")
}

func TestAnOverlapThatIsOverHasItsEntry(t *testing.T) {
	unit := open(t)
	unit.has("first", "second")
	if _, err := unit.put("third", 0); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := unit.EndOverlaps(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	unit.expect("states", unit.states(), "3 current", "2 destroyed", "1 overlap")
	unit.expect("entries", unit.chain.said(), "created 1", "rotated 2", "rotated 3", "overlap_ended 2")
	unit.expect("news", unit.told(), "created 1", "rotated 2", "rotated 3")
	if over := unit.store.kept[models][1]; over.DestroyedBy != "" || over.Destroyed.IsZero() {
		t.Errorf("the version %+v", over)
	}
	unit.compare()
	unit.expect("news after a comparison", unit.told(), "created 1", "rotated 2", "rotated 3")
}

func TestCredentialsThatExpireSoon(t *testing.T) {
	unit := open(t)
	for days, expected := range map[int]int{15: 0, 13: 1} {
		_, err := unit.Put(t.Context(), models, secrets.NewVersion{
			Value: "a value", Reason: because, Expires: wire.At(time.Now().AddDate(0, 0, days)),
		}, justNow(dora))
		if err != nil {
			t.Fatal(err)
		}
		if found, err := unit.Expiring(t.Context()); err != nil || len(found) != expected {
			t.Errorf("with %d days left: %+v, %v", days, found, err)
		}
	}
}
