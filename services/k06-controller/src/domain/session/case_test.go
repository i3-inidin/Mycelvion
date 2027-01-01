package session_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestAnInputThatTheAgentMustNotHaveEndsTheTest(t *testing.T) {
	made := starting(t, func(basis *session.Basis) { basis.Mode = session.Test })
	made.Reject(&marks.Refusal{Mark: marks.Untrusted}, start)
	if made.State != session.Ended || made.EndReason != session.Failed || made.Fault != "" ||
		made.Error != "k06.forbidden.rule_of_two" {
		t.Errorf("%+v", made)
	}
	facts := made.Take().Facts
	if len(facts) != 2 || facts[0].Refused != marks.Untrusted || facts[1].Change != session.Over {
		t.Errorf("others hear %+v", facts)
	}
}
