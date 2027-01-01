// Tests of the keys that go at the end of an erasure.

package requests

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// keepers are holders with keys of a person.
var keepers = []Holder{
	{Component: "k02", First: true, Rings: []Rings{{Purpose: "k02.order"}}},
	{Component: "k12", Rings: []Rings{{Purpose: "k12.user"}}},
	{Component: "k13", Rings: []Rings{{Purpose: "k13.person", ByYear: true}}},
}

// withKeys returns a request that asks the keepers and that K02 has answered.
func withKeys(t *testing.T, kind Kind, result Result) *Request {
	t.Helper()
	made := Request{ID: wire.NewID(), Kind: kind}.Open(keepers, noon)
	made.Told = true
	made.asks(noon)
	made.says(t, "k02", result, noon)
	made.asks(noon.Add(quiet))
	return &made
}

// orders returns the names of the rings that K18 gets to destroy in a round, and lets it answer with a
// state.
func (r *Request) orders(at time.Time, state KeyState, held ...string) string {
	r.Release(held, at)
	var found []string
	for _, each := range r.Orders(keepers, held, at) {
		found = append(found, strings.TrimSuffix(fmt.Sprintf("%s %d %s", each.Purpose, each.Year, each.Class), " 0 "))
		var made Certificate
		if state != KeyMissing && state != KeyHeld {
			made.ID = wire.NewID()
		}
		if state == KeyExecuted {
			made.Executed, made.Evidence = wire.At(at), wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}
		}
		each.Answer(state, made, at)
	}
	return strings.Join(found, ", ")
}

const chain2026 = "k13.person 2026 short, k13.person 2026 standard, k13.person 2026 long"

// The evidence chain has no keys of the years before it began. Where nobody knows that, or its clock has been wrong,
// no year is left out.
func TestKeysAreNamedSinceTheEvidenceChainBegan(t *testing.T) {
	at := func(year int) time.Time { return time.Date(year, 7, 1, 12, 0, 0, 0, time.UTC) }
	newYear := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	for name, test := range map[string]struct {
		began time.Time
		years []int
	}{
		"a year before":                {at(2027), []int{2027, 2028}},
		"this year":                    {at(2028), []int{2028}},
		"still the year before in UTC": {newYear.In(time.FixedZone("", 7200)), []int{2026, 2027, 2028}},
		"nobody knows":                 {time.Time{}, []int{2026, 2027, 2028}},
		"by a clock that was ahead":    {at(2029), []int{2026, 2027, 2028}},
		"still to come this year":      {at(2028).Add(time.Hour), []int{2026, 2027, 2028}},
		"by a clock that was behind":   {at(1970), []int{2026, 2027, 2028}},
	} {
		var years []int
		for _, holder := range Since(keepers, test.began) {
			for _, rings := range holder.Rings {
				for _, ring := range rings.all(at(2028)) {
					if rings.ByYear && ring.Class == "short" {
						years = append(years, ring.Year)
					}
				}
			}
		}
		if !slices.Equal(years, test.years) {
			t.Errorf("%s: %v", name, years)
		}
	}
	if slices.ContainsFunc(keepers, func(each Holder) bool {
		return slices.ContainsFunc(each.Rings, func(rings Rings) bool { return !rings.Began.IsZero() })
	}) {
		t.Error("the registry itself has changed")
	}
}

func TestKeysGoWhenEveryHolderHasErased(t *testing.T) {
	request := withKeys(t, Erasure, Done)
	if found := request.orders(noon, KeyExecuted); found != "" {
		t.Errorf("before the holders have confirmed K17 destroys %q", found)
	}
	request.says(t, "k12", Done, noon)
	request.says(t, "k13", Done, noon)
	if found := request.orders(noon, KeyRequested); found != "k02.order, k12.user, "+chain2026 {
		t.Errorf("K17 destroys %q", found)
	}
	if request.Destroyed() || request.State() != Closing || !slices.Equal(request.Missing(), []string{KeyService}) {
		t.Errorf("while K18 works: %s, waits for %q", request.State(), request.Missing())
	}
	if found := request.orders(noon, KeyExecuted); found != "k02.order, k12.user, "+chain2026 || !request.Destroyed() {
		t.Errorf("K17 asks K18 again for %q, destroyed: %t", found, request.Destroyed())
	}
	if len(request.Missing()) != 0 || request.orders(noon, KeyExecuted) != "" {
		t.Error("K17 still waits for K18")
	}
}

// A restore of K18 can bring a ring back as long as the evidence chain does not have its destruction.
func TestAKeyIsGoneWhenTheEvidenceChainHasIt(t *testing.T) {
	request := withKeys(t, Erasure, Done)
	request.says(t, "k12", Done, noon)
	request.says(t, "k13", Done, noon)
	if request.orders(noon, KeyExecuted); !request.Destroyed() || request.Unrecorded(noon.Add(day)) {
		t.Fatal("with an entry for every key K17 still waits")
	}
	for _, state := range []KeyState{KeyExecuted, KeyComplete} {
		key := &request.Keys[1]
		key.Answer(state, Certificate{ID: wire.NewID(), Executed: wire.At(noon)}, noon)
		if request.Destroyed() || request.Finished() || !slices.Equal(request.Missing(), []string{KeyService}) {
			t.Errorf("%s without an entry: destroyed %t, waits for %q", state, request.Destroyed(), request.Missing())
		}
		if request.Unrecorded(noon.Add(soon-time.Second)) || !request.Unrecorded(noon.Add(soon)) {
			t.Errorf("%s without an entry: people are not told after an hour", state)
		}
	}
	if found := request.orders(noon, KeyExecuted); found != "k12.user" || !request.Destroyed() {
		t.Errorf("K17 asks again for %q, destroyed: %t", found, request.Destroyed())
	}
}

// That there never was a key is an answer, but not after a certificate of it that the evidence chain does not have.
func TestACertificateIsNotTakenBack(t *testing.T) {
	request := withKeys(t, Erasure, Done)
	request.says(t, "k12", Done, noon)
	request.says(t, "k13", Done, noon)
	request.orders(noon, KeyMissing)
	if !request.Destroyed() || request.Contradicted() {
		t.Fatal("K18 has no key and K17 still waits")
	}
	for _, state := range []KeyState{KeyRequested, KeyExecuted} {
		key, given := &request.Keys[1], Certificate{ID: wire.NewID()}
		key.Answer(state, given, noon)
		key.Answer(KeyMissing, Certificate{}, noon)
		if key.State != KeyContradicted || key.Certificate != given || !request.Contradicted() || request.Destroyed() {
			t.Errorf("after %s: %s, destroyed %t", state, key.State, request.Destroyed())
		}
		if found := request.orders(noon, KeyExecuted); found != "k12.user" || !request.Destroyed() {
			t.Errorf("K18 has the key again and K17 asks for %q, destroyed: %t", found, request.Destroyed())
		}
	}
}

// A request that goes on for more than a year needs the keys of the new year too.
func TestEveryYearOfTheEvidenceChainHasItsKeys(t *testing.T) {
	request := withKeys(t, Erasure, Done)
	request.says(t, "k12", Done, noon)
	request.says(t, "k13", Done, noon)
	wanted := "k02.order, k12.user, " + chain2026 + ", " + strings.ReplaceAll(chain2026, "2026", "2027")
	if found := request.orders(noon.AddDate(1, 0, 0), KeyExecuted); found != wanted {
		t.Errorf("K17 destroys %q", found)
	}
	if len(request.Certificates()) != 8 {
		t.Errorf("certificates %q", request.Certificates())
	}
}

func TestALegalHoldKeepsTheKeysOfItsHolders(t *testing.T) {
	request := withKeys(t, Erasure, Done)
	request.says(t, "k12", RefusedHold, noon)
	request.says(t, "k13", Done, noon)
	if found := request.orders(noon, KeyExecuted, "k12"); found != "k02.order, "+chain2026 {
		t.Errorf("under the hold K17 destroys %q", found)
	}
	if request.State() != KeptByLegalHold || request.Destroyed() || len(request.Missing()) != 0 {
		t.Errorf("under the hold: %s, waits for %q", request.State(), request.Missing())
	}
	later := noon.Add(quiet + apart)
	request.Release(nil, later)
	if request.State() != WaitingForHolders || request.keepsKeys() {
		t.Errorf("after the hold: %s", request.State())
	}
	request.asks(later)
	request.says(t, "k12", Done, later)
	if found := request.orders(later, KeyHeld); found != "k12.user" {
		t.Errorf("after the hold K17 destroys %q", found)
	}
	if found := request.orders(later.Add(time.Minute), KeyExecuted); found != "" || request.State() != KeptByLegalHold {
		t.Errorf("K18 sees another hold and K17 asks at once for %q, %s", found, request.State())
	}
	if found := request.orders(later.Add(apart), KeyExecuted); found != "k12.user" || !request.Destroyed() {
		t.Errorf("an hour later K17 destroys %q", found)
	}
}

// As long as K02 has the person, something can come under the pseudonym. What was destroyed until then has
// to be destroyed once more, and K18 has to see that as an order of its own.
func TestKeysGoASecondTimeAfterTheErasureInK02(t *testing.T) {
	request := withKeys(t, Erasure, RefusedHold)
	request.says(t, "k12", Done, noon)
	request.says(t, "k13", Done, noon)
	if found := request.orders(noon, KeyExecuted, "k02"); found != "k12.user, "+chain2026 {
		t.Errorf("while K02 keeps the person K17 destroys %q", found)
	}
	later := noon.Add(apart)
	request.Release(nil, later)
	request.asks(later)
	request.says(t, "k02", Done, later)
	request.asks(later.Add(quiet))
	if found := request.orders(later.Add(quiet), KeyExecuted); found != "" {
		t.Errorf("before the others have erased again K17 destroys %q", found)
	}
	request.says(t, "k12", Done, later)
	request.says(t, "k13", Done, later)
	processes := map[wire.ID]bool{}
	for _, each := range request.Orders(keepers, nil, later) {
		processes[each.Process] = true
	}
	// K02's own ring is still the first order, and the four others have one of their own.
	if found := request.orders(later, KeyExecuted); found != "k02.order, k12.user, "+chain2026 || len(processes) != 5 {
		t.Errorf("in the end K17 destroys %q with %d orders", found, len(processes))
	}
	if !request.Destroyed() || len(request.Certificates()) != 9 {
		t.Errorf("in the end: %s, %d certificates", request.State(), len(request.Certificates()))
	}
}

// K18 answers with the certificate of the last time when nothing has come since.
func TestTwoOrdersWithOneCertificateAreProvenOnce(t *testing.T) {
	first, second := Certificate{ID: wire.NewID()}, Certificate{ID: wire.NewID()}
	request := Request{Keys: []Key{
		{Certificate: first}, {Certificate: second}, {State: KeyMissing}, {Certificate: first},
	}}
	if found := request.Certificates(); !slices.Equal(found, []wire.ID{first.ID, second.ID}) {
		t.Errorf("certificates %q", found)
	}
}

func TestOnlyAnErasureDestroysKeys(t *testing.T) {
	for _, kind := range Kinds {
		if kind == Erasure {
			continue
		}
		request := withKeys(t, kind, NothingHeld)
		request.says(t, "k12", NothingHeld, noon)
		request.says(t, "k13", NothingHeld, noon)
		if found := request.orders(noon, KeyExecuted); found != "" || request.Destroyed() {
			t.Errorf("%s destroys %q", kind, found)
		}
	}
}

func TestAKeyIsCompleteWhenNoBackupHasIt(t *testing.T) {
	free := noon.Add(30 * day)
	key := Key{State: KeyExecuted, Certificate: Certificate{BackupFreeFrom: wire.At(free)}}
	if before, after := key.StateAt(noon), key.StateAt(free); before != KeyExecuted || after != KeyComplete {
		t.Errorf("%s and then %s", before, after)
	}
}
