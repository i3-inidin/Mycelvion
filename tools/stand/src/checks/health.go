// Whether a unit can do its work: the one operation that every unit has, whatever its component provides
// (K18 LLD 5.6). It must not depend on the trust kernel, because people ask just when that is missing.

package checks

import (
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// contracts returns the interfaces that a unit answers: the one that every unit has, and those that its
// description names. A program that is not ours has only the first one, and its companion answers it.
func (r *round) contracts(of installation.Unit) []*contract.Contract {
	found := []*contract.Contract{unit.HealthContract}
	for _, name := range of.Provides {
		found = append(found, r.units.Contract(name))
	}
	return found
}

// asksForHealth reports whether an operation asks a unit how it is.
func asksForHealth(operation *contract.Operation) bool {
	return operation != nil && operation.Contract().Name == unit.HealthContract.Name
}

// told judges what a unit says when somebody asks how it is, with the trust kernel and without it: whoever
// may ask gets an answer, and everyone else is refused. The refusal names no entry in the evidence chain,
// because K13 may be what is missing.
func told(allowed bool, refusal *problem.Problem) error {
	switch {
	case refusal == nil && allowed:
		return nil
	case refusal == nil:
		return errors.New("the unit tells a stranger how it is")
	case !allowed && refusal.HasReason("forbidden.edge"):
		return nil
	}
	return fmt.Errorf("the unit does not say how it is, but answers with %s", refusal.Code)
}
