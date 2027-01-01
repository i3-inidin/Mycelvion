// What a session of mode test has besides (K06 LLD 3.1).

package session

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// notAllowed is the code of something that the rule of two does not let happen.
const notAllowed = "forbidden.rule_of_two"

// Case says which run of which case of K08 a test is.
type Case struct {
	TestRun    wire.ID `json:"test_run"`
	Name       string  `json:"case"`
	Repetition int     `json:"repetition"`
	// Model is the one of the definition with which the agent is tested.
	Model string `json:"model"`
}

// Reject ends a session whose input already needs a mark that the agent must not have. A test is kept with
// that, where every other session does not start.
func (s *Session) Reject(refusal *marks.Refusal, now time.Time) {
	_ = s.block(refusal, "", "")
	s.Break(own+notAllowed, now)
}
