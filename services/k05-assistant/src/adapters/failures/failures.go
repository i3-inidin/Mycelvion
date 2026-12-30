// Package failures says what a failed call to another component means for an answer (K05 LLD 7).
package failures

import (
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// Patience is how long a call for an answer may take. It is more than any answer has: the deadline of the
// answer decides, and there is none for its single steps (K05 LLD 6).
const Patience = 5 * time.Minute

// Of returns the error of a call as the domain knows it: a part is missing. What concerns the person or a
// defect of this component is not about a part and stays as it is, and so does an error that already says
// what is missing.
func Of(part answers.Missing, err error) error {
	if _, said := errors.AsType[*answers.Failure](err); said || errors.Is(err, answers.ErrNoModel) {
		return err
	}
	if own, known := problem.As(err); known &&
		(own.HasReason("forbidden.denied") || own.HasReason("internal.unexpected")) {
		return err
	}
	return &answers.Failure{Part: part, Cause: err}
}
