// Tests of the rules: what the entries of K17 say about a database that came back from a backup.

package losses

import (
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// at is an entry some hours after noon.
func at(hours uint32) Origin {
	return Origin{
		At: noon.Add(time.Duration(hours) * time.Hour), Area: "sales", By: "p-lena",
		Entry: wire.EvidenceRef{Sequence: uint64(hours)},
	}
}

func TestSinceWhenEntriesAreRead(t *testing.T) {
	moment := func(by time.Duration) *time.Time {
		at := noon.Add(by)
		return &at
	}
	beginning := time.Unix(0, 0)
	for name, each := range map[string]struct {
		before *time.Time
		wanted time.Time
	}{
		"never compared":      {nil, beginning},
		"a day ago":           {moment(-24 * time.Hour), noon.Add(-48 * time.Hour)},
		"a clock a bit ahead": {moment(time.Second), noon.Add(time.Second - 24*time.Hour)},
		"a time to come":      {moment(time.Hour), beginning},
	} {
		if found := Since(each.before, noon); !found.Equal(each.wanted) {
			t.Errorf("%s: %s instead of %s", name, found, each.wanted)
		}
	}
}

func TestWhatHasToBeInTheDatabase(t *testing.T) {
	var said Said
	said.Request("erasure", requests.Erasure, requests.WasOpened, at(1))
	said.Request("erasure", requests.Erasure, requests.WasConfirmed, at(2))
	said.Request("refused", requests.Erasure, requests.WasOpened, at(1))
	said.Request("refused", requests.Erasure, requests.WasRejected, at(3))
	said.Request("other", requests.Access, requests.WasRejected, at(3))
	said.Request("complete", requests.Access, requests.WasOpened, at(1))
	said.Request("complete", requests.Access, requests.WasCompleted, at(48))
	said.Request("older", requests.Erasure, requests.WasConfirmed, at(1))
	complete := Loss{ID: "complete", Kind: "access", Area: "sales"}
	erasure := Loss{ID: "erasure", Kind: "erasure", Area: "sales"}
	if found := said.Opened(noon); !reflect.DeepEqual(found, []Loss{complete, erasure}) {
		t.Errorf("opened: %+v", found)
	}
	// What is over for long enough can have gone at the end of retention.
	if found := said.Opened(noon.Add(36 * time.Hour)); !reflect.DeepEqual(found, []Loss{erasure}) {
		t.Errorf("after the end of retention: %+v", found)
	}
	refused := []Refusal{{ID: "other", Origin: at(3)}, {ID: "refused", Origin: at(3)}}
	if found := said.Refused(); !reflect.DeepEqual(found, refused) {
		t.Errorf("refused: %+v", found)
	}
	erasures := []Loss{{ID: "refused", Kind: "erasure", Area: "sales"}}
	if found := said.RefusedErasures(noon.Add(-24 * time.Hour)); !reflect.DeepEqual(found, erasures) {
		t.Errorf("refused erasures: %+v", found)
	}
	if found := said.RefusedErasures(noon); len(found) != 0 {
		t.Errorf("refused erasures after the end of retention: %+v", found)
	}
}

func TestWhichHoldsKeepData(t *testing.T) {
	var said Said
	for id, changes := range map[wire.ID][]holds.Change{
		"a-confirmed": {holds.Proposal, holds.Confirmation},
		"b-ending":    {holds.ReleaseProposal},
		"c-kept":      {holds.Confirmation, holds.ReleaseProposal, holds.ReleaseRejection},
		"d-released":  {holds.Confirmation, holds.ReleaseProposal, holds.Release},
		"e-proposed":  {holds.Proposal},
		"f-rejected":  {holds.Proposal, holds.Rejection},
	} {
		hours := uint32(0)
		for _, each := range changes {
			hours++
			said.Hold(id, each, at(hours))
		}
	}
	loss := func(id wire.ID) Loss { return Loss{id, LegalHold, "sales"} }
	wanted := []Hold{
		{Loss: loss("a-confirmed"), Confirmed: at(2)}, {Loss: loss("b-ending")},
		{Loss: loss("c-kept"), Confirmed: at(1)},
	}
	if found := said.InForce(); !reflect.DeepEqual(found, wanted) {
		t.Errorf("in force: %+v", found)
	}
	if found := said.Proposed(); !reflect.DeepEqual(found, []Loss{{"e-proposed", ProposedHold, "sales"}}) {
		t.Errorf("proposed: %+v", found)
	}
}

func TestTheNotice(t *testing.T) {
	if found := Notice(nil); found != "" {
		t.Errorf("without a loss: %q", found)
	}
	found := Notice([]Count{
		{"access", 2, at(1).At}, {LegalHold, 1, at(3).At}, {"objection", 1, at(2).At}, {"erasure", 4, at(1).At},
		{ProposedHold, 2, at(1).At},
	})
	wanted := "the database lacks what the evidence chain has: erasures: 4, legal holds: 1, " +
		"proposed legal holds: 2, other requests: 3, the last found at 2026-01-14T15:00:00.000Z"
	if found != wanted {
		t.Errorf("%q", found)
	}
}
