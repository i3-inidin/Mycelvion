// Package failures says what a failed call to another component means for an answer (K05 LLD 7).
package failures

import (
	"context"
	"errors"
	"strings"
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

// Passing reports whether something does not work for now that everybody needs: another component, the database or
// this unit is halted, away or out of time. A failure of another kind is about the one thing that was tried.
func Passing(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	known, found := problem.As(err)
	return found && (known.Class == problem.Halted || known.Class == problem.Unavailable)
}

// late is the reason of what has ended because the time was up, or because nobody waited any more.
const late = "unavailable.deadline"

// Code names a cause by its error code: that of the component where it began, or one of this component for
// what began here.
func Code(own *problem.Catalogue, cause error) string {
	known, found := problem.As(cause)
	_, unusable := errors.AsType[*answers.Failure](cause)
	switch {
	case found && !strings.HasSuffix(known.First().Code, "."+late):
		return known.First().Code
	case found, errors.Is(cause, context.DeadlineExceeded), errors.Is(cause, context.Canceled):
		// The other components get the deadline of the answer, so one of them can notice it before this one.
		return own.New(late).Code
	case unusable:
		// A component has answered, but nobody can use what it has said.
		return own.New("internal.bad_response").Code
	}
	return own.New("internal.unexpected").Code
}
