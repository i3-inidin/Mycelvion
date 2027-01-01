package tokens

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// When somebody refuses a question of K19, its entry is about that and says nothing about K03.
func TestARefusalOfK19ItselfNamesNoEntryOfK03(t *testing.T) {
	k11, k19 := problem.Shared("k11"), problem.Shared("k19")
	received := k19.New("forbidden.denied", problem.WithEvidence(wire.EvidenceRef{Sequence: 7}),
		problem.Via("k16", "getReservation", problem.Shared("k16").New("forbidden.edge")))
	err := New(nil, nil, k11).refusal(k11.New("forbidden.denied", problem.Via("k19", "issue", received)))
	if _, named := errors.AsType[*declaration.DeniedError](err); named || !errors.Is(err, declaration.ErrDenied) {
		t.Errorf("%v", err)
	}
}
