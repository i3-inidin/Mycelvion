package pseudonyms_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/pseudonyms"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

// vault stands for K18 and for the table of the hash keys. It seals by writing the place in front.
type vault struct {
	stored  map[people.Period]keys.Sealed
	failure error
}

func (v *vault) Seal(_ context.Context, value []byte, place string) (keys.Sealed, error) {
	return keys.Sealed{Key: "k12.data/test@1", Data: append([]byte(place+"\n"), value...)}, v.failure
}

func (v *vault) Open(_ context.Context, sealed keys.Sealed, place string) ([]byte, error) {
	if v.failure != nil {
		return nil, v.failure
	}
	value, found := bytes.CutPrefix(sealed.Data, []byte(place+"\n"))
	if !found {
		return nil, keys.ErrSealed
	}
	return value, nil
}

func (v *vault) HashKey(_ context.Context, period people.Period) (keys.Sealed, bool, error) {
	key, found := v.stored[period]
	return key, found, nil
}

func (v *vault) AddHashKey(_ context.Context, period people.Period, key keys.Sealed) (keys.Sealed, error) {
	if first, found := v.stored[period]; found {
		return first, nil
	}
	v.stored[period] = key
	return key, nil
}

// hash returns the hash of a person.
func hash(t *testing.T, hashes *pseudonyms.Hashes, period people.Period, person wire.Pseudonym) []byte {
	t.Helper()
	made, err := hashes.Person(t.Context(), period, person)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// The hashes of a person in two areas or two years have nothing in common, but two instances of the
// unit know a person by the same one.
func TestAHashHoldsForOneAreaAndOneYear(t *testing.T) {
	kept := &vault{stored: map[people.Period]keys.Sealed{}}
	hashes, other := pseudonyms.New(kept, kept, slog.Default()), pseudonyms.New(kept, kept, slog.Default())
	sales := people.Period{Area: "sales", Year: 2026}
	first := hash(t, hashes, sales, anna)
	if !bytes.Equal(first, hash(t, hashes, sales, anna)) || !bytes.Equal(first, hash(t, other, sales, anna)) {
		t.Error("a person has two hashes in one period")
	}
	for _, different := range [][]byte{
		hash(t, hashes, sales, ben),
		hash(t, hashes, people.Period{Area: "sales", Year: 2027}, anna),
		hash(t, hashes, people.Period{Area: "legal", Year: 2026}, anna),
	} {
		if bytes.Equal(first, different) {
			t.Error("the hash is known elsewhere")
		}
	}
	content, err := hashes.Content(t.Context(), sales, []byte(anna))
	if err != nil || bytes.Equal(first, content) {
		t.Errorf("the hash of a content shows a person: %v", err)
	}
	if bytes.Contains(kept.stored[sales].Data, []byte(anna)) {
		t.Error("the key holds a pseudonym")
	}
}

// While K18 does not answer, runs are recorded with the keys that are there. When K18 refuses, that ends.
func TestK18DecidesHowLongAKeyIsUsed(t *testing.T) {
	kept := &vault{stored: map[people.Period]keys.Sealed{}}
	hashes := pseudonyms.New(kept, kept, slog.New(slog.DiscardHandler))
	catalogue, sales := servicetest.Catalogue(t, "k12"), people.Period{Area: "sales", Year: 2026}
	first := hash(t, hashes, sales, anna)

	kept.failure = catalogue.New("halted.keys")
	hashes.Renew(t.Context())
	if hashes.Confirmed() == nil || !bytes.Equal(first, hash(t, hashes, sales, anna)) {
		t.Error("recording ends, or nobody hears that K18 does not answer")
	}
	if _, err := hashes.Person(t.Context(), people.Period{Area: "legal", Year: 2026}, anna); err == nil {
		t.Error("a new key is made without K18")
	}
	kept.failure = nil
	hashes.Renew(t.Context())
	if err := hashes.Confirmed(); err != nil {
		t.Errorf("K18 answers again: %v", err)
	}

	kept.failure = catalogue.New("forbidden.denied")
	hashes.Renew(t.Context())
	if _, err := hashes.Person(t.Context(), sales, anna); err == nil {
		t.Error("the key is used although K18 refuses it")
	}
}
