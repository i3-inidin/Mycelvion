// Why a question stays without an answer although nothing is wrong with it.

package answers

import "errors"

// ErrNoModel says that no model may take the data class. The assistant then abstains (NotAllowedModel).
var ErrNoModel = errors.New("no model may take this data class")

// Failure says that a part did not work. The question then ends with the outcome Unavailable, never with
// an answer from what is left.
type Failure struct {
	Part Missing
	// Cause is what the part said, with its error code.
	Cause error
}

// Error implements error.
func (f *Failure) Error() string { return "without " + string(f.Part) + ": " + f.Cause.Error() }

// Unwrap returns the cause.
func (f *Failure) Unwrap() error { return f.Cause }
