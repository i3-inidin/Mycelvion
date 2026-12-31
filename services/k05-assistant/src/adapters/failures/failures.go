// Package failures says what a failed call to another component means for an answer (K05 LLD 7).
package failures

import (
	"context"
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

// Code names a cause by its error code: that of the component where it began, or one of this component for
// what began here.
func Code(own *problem.Catalogue, cause error) string {
	if known, found := problem.As(cause); found {
		return known.First().Code
	}
	reason := "internal.unexpected"
	if _, unusable := errors.AsType[*answers.Failure](cause); unusable {
		// A component has answered, but nobody can use what it has said.
		reason = "internal.bad_response"
	}
	if errors.Is(cause, context.DeadlineExceeded) || errors.Is(cause, context.Canceled) {
		// The time was up, or nobody waited any more.
		reason = "unavailable.deadline"
	}
	return own.New(reason).Code
}
