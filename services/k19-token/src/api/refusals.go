// Refusals of the domain as errors of the contract.

package api

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// refusals has the code of the contract for what the domain refuses. The cause is in the log; the
// caller learns the class.
var refusals = []struct {
	cause error
	code  string
}{
	{ledger.ErrUnknown, "invalid.not_found"},
}

// refusal returns the error of the contract for an error of the domain, and any other as it is.
func refusal(err error) error {
	for _, each := range refusals {
		if errors.Is(err, each.cause) {
			return Catalogue.New(each.code, problem.WithCause(err))
		}
	}
	return err
}
