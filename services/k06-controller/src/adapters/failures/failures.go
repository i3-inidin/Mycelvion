// Package failures tells the domain whose fault it is when another component does not do what an agent under
// test wants (K06 LLD 3.1).
package failures

import (
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
)

// unexpected is the code of an error that is no problem.
const unexpected = "k06.internal.unexpected"

// Of returns the error of a call as a cases.Mistake if the component has answered with a code for which the
// agent is to blame, and as a cases.Breakdown otherwise. A code of the component itself counts before the one
// that K06 has made of it.
func Of(err error, blames func(reason string) bool) error {
	if received, answered := client.Received(err); answered {
		if _, reason, _ := strings.Cut(received.Code, "."); blames(reason) {
			return &cases.Mistake{Code: received.Code, Cause: err}
		}
		return &cases.Breakdown{Code: received.Code, Cause: err}
	}
	if own, known := problem.As(err); known {
		return &cases.Breakdown{Code: own.Code, Cause: err}
	}
	return &cases.Breakdown{Code: unexpected, Cause: err}
}

// Invalid reports whether a component has refused the content of a request. What K06 adds to it is always the
// same, so the content is that of the agent.
func Invalid(reason string) bool { return strings.HasPrefix(reason, "invalid.") }
