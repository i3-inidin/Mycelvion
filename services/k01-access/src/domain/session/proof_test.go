package session_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

func TestOnlyTheApplicationKnowsTheProof(t *testing.T) {
	proof := session.Proof("value")
	if len(proof) != 43 || !session.Proves("value", proof) {
		t.Errorf("the proof is %q", proof)
	}
	for _, shown := range []string{"", "value", session.Proof("another value")} {
		if session.Proves("value", shown) {
			t.Errorf("%q is a proof as well", shown)
		}
	}
}
