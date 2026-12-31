package api

import (
	"fmt"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// K02 does not say why it gives nothing. Its entry in the evidence chain does, and the log leads there.
func TestTheRefusalOfK02StaysInTheProblem(t *testing.T) {
	entry := wire.EvidenceRef{Sequence: 7, Hash: "sha256:of-the-entry"}
	of := problem.Shared("k02").New("forbidden.denied", problem.WithEvidence(entry))
	refusal := Catalogue.New("forbidden.denied", problem.Via("k02", "token", of))
	for code, err := range map[string]error{
		"k01.forbidden.signed_out": notOpen(fmt.Errorf("no token: %w: %w", session.ErrOver, refusal)),
		"k01.invalid.sign_in":      unfinished(fmt.Errorf("no token: %w: %w", signin.ErrStale, refusal), signin.Next{}),
	} {
		failure, isProblem := problem.As(err)
		if !isProblem || failure.Code != code || failure.Provider != "k02" || len(failure.Hops) != 1 {
			t.Errorf("%s: the problem is %+v", code, failure)
			continue
		}
		if first := failure.First(); first.Code != of.Code || first.Evidence == nil || *first.Evidence != entry {
			t.Errorf("%s: the origin is %+v", code, first)
		}
	}
	if failure, _ := problem.As(notOpen(session.ErrOver)); failure.Origin != nil || failure.Provider != "" {
		t.Errorf("a session that ends here has an origin elsewhere: %+v", failure)
	}
}
