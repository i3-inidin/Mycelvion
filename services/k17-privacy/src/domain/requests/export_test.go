// Tests of who gets the data of an access request, and until when.

package requests

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	mia  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp45"
	lena wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
)

// answered returns a request that Dora has opened for Mia. All have confirmed, and K16 hands over data in an
// access request.
func answered(t *testing.T, kind Kind) *Request {
	t.Helper()
	made := opened(kind)
	made.Subject, made.Opener = mia, dora
	made.asks(noon)
	made.says(t, "k02", NothingHeld, noon)
	made.asks(noon.Add(time.Hour))
	made.says(t, "k12", NothingHeld, noon)
	said := Confirmation{Result: Done, Round: 1}
	if kind == Access {
		said.Export = "/v1/data-requests/1/usage"
	}
	if _, err := made.Confirm("k16", said, noon); err != nil {
		t.Fatal(err)
	}
	return made
}

func TestWhoGetsTheDataOfAnAccessRequest(t *testing.T) {
	made := answered(t, Access)
	if err := made.CheckExport(mia, "k16", noon); !errors.Is(err, ErrState) || !made.ExportUntil().IsZero() {
		t.Errorf("before the end: %v, until %s", err, made.ExportUntil())
	}
	made.Complete(noon)
	if until := made.ExportUntil(); until != noon.Add(7*day) {
		t.Errorf("until %s", until)
	}
	last := noon.Add(7*day - time.Second)
	for name, each := range map[string]struct {
		by     wire.Pseudonym
		holder string
		at     time.Time
		wanted error
	}{
		"the person concerned":               {mia, "k16", last, nil},
		"whoever has opened it":              {dora, "k16", last, nil},
		"another data protection officer":    {lena, "k16", last, ErrNotTheirs},
		"a holder that has nothing":          {mia, "k12", last, ErrUnknown},
		"a component that is no holder":      {mia, "k07", last, ErrUnknown},
		"the person after the seventh day":   {mia, "k16", noon.Add(7 * day), ErrOver},
		"somebody else after the last day":   {lena, "k16", noon.Add(7 * day), ErrNotTheirs},
		"a holder with nothing after a week": {mia, "k12", noon.Add(7 * day), ErrUnknown},
	} {
		if err := made.CheckExport(each.by, each.holder, each.at); !errors.Is(err, each.wanted) {
			t.Errorf("%s: %v instead of %v", name, err, each.wanted)
		}
	}
}

func TestOnlyACompleteAccessRequestHandsDataOver(t *testing.T) {
	erased := answered(t, Erasure)
	erased.Complete(noon)
	if err := erased.CheckExport(mia, "k16", noon); !errors.Is(err, ErrUnknown) || !erased.ExportUntil().IsZero() {
		t.Errorf("an erasure: %v, until %s", err, erased.ExportUntil())
	}
	refused := answered(t, Access)
	refused.Refused, refused.Ended = true, noon
	if err := refused.CheckExport(mia, "k16", noon); !errors.Is(err, ErrState) || !refused.ExportUntil().IsZero() {
		t.Errorf("a refused request: %v, until %s", err, refused.ExportUntil())
	}
	empty := opened(Access)
	empty.asks(noon)
	for _, each := range []string{"k02", "k12", "k16"} {
		empty.says(t, each, NothingHeld, noon)
	}
	empty.Complete(noon)
	if until := empty.ExportUntil(); !until.IsZero() {
		t.Errorf("there is nothing to fetch, but until %s", until)
	}
}
