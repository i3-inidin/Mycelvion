package sandbox_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
)

func TestASandboxGivesEverythingOrDoesNotCount(t *testing.T) {
	all := []sandbox.Demand{
		sandbox.OwnKernel, sandbox.OneProgram, sandbox.NoRights, sandbox.NoFiles, sandbox.OneWay,
		sandbox.NothingGiven, sandbox.Bounded, sandbox.OneLife,
	}
	if err := (sandbox.Assurance{Isolation: "gvisor", Enforced: all}).Check(); err != nil {
		t.Error(err)
	}
	if err := (sandbox.Assurance{Enforced: all}).Check(); !errors.Is(err, sandbox.ErrNone) {
		t.Errorf("without a name for the isolation: %v", err)
	}
	for place, demand := range all {
		fewer := slices.Delete(slices.Clone(all), place, place+1)
		if err := (sandbox.Assurance{Isolation: "gvisor", Enforced: fewer}).Check(); !errors.Is(err, sandbox.ErrNone) {
			t.Errorf("without %s: %v", demand, err)
		}
	}
}
