// What K08 says about the tests of an agent of the platform (K04 LLD 2.2 and 3, step 2).

package registry

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// passed is the state of a run in which an agent did all it must (contract k08.builder.v1).
const passed = "passed"

// TestRun is a run of the tests of an agent. Its zero value is one that K08 does not have.
type TestRun struct {
	State string
	// Hash is that of the manifest that was tested.
	Hash wire.Hash
}

// Tests knows the runs of K08, as far as the person behind the call may see them.
type Tests interface {
	Run(ctx context.Context, id wire.ID) (TestRun, error)
}

// tested refuses a version that K08 has not tested exactly as it is registered.
func (r *Registry) tested(ctx context.Context, version Version) error {
	if version.TestRun == "" {
		return refuse(NotPassed, "the version names no test run")
	}
	run, err := r.tests.Run(ctx, version.TestRun)
	switch {
	case err != nil:
		return err
	case run.State == "":
		return refuse(NotPassed, "K08 does not have the test run that the version names")
	case run.State != passed:
		return refuse(NotPassed, "the test run that the version names is "+run.State)
	case run.Hash != version.Hash:
		return refuse(NotPassed, "the test run that the version names is about another manifest")
	}
	return nil
}
