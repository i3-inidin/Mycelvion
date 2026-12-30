// The rules for descriptions: a connection that no contract allows is a fault, and so is a program that
// nobody uses.

package installation

import (
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// entrance is the only component that callers without a certificate of the installation reach.
const entrance = "k01"

// faults collects what is wrong with the descriptions.
type faults struct {
	units *Installation
	found []error
}

// add records a fault.
func (f *faults) add(format string, arguments ...any) {
	f.found = append(f.found, fmt.Errorf(format, arguments...))
}

// check reports every connection that the contracts do not allow.
func (i *Installation) check() error {
	faults := &faults{units: i}
	workloads, doors := map[string]string{}, map[string]string{}
	for _, unit := range i.Units {
		if other := workloads[unit.Workload]; other != "" {
			faults.add("%s and %s have the same workload", other, unit.Name)
		}
		workloads[unit.Workload] = unit.Name
		if componentOf(unit.Name) != unit.Component() {
			faults.add("%s has the workload of another component", unit.Name)
		}
		if unit.Door != "" {
			faults.door(unit, doors[unit.Door])
			doors[unit.Door] = unit.Name
		}
		faults.contracts(unit)
		faults.configuration(unit)
		faults.programs(unit)
	}
	return errors.Join(faults.found...)
}

// contracts checks what a unit provides, calls and does on the event transport.
func (f *faults) contracts(unit Unit) {
	providers := f.units.providers
	for _, name := range unit.Provides {
		switch {
		case componentOf(name) != unit.Component():
			f.add("%s provides %s of another component", unit.Name, name)
		case providers[name] != "":
			f.add("%s is provided by %s and by %s", name, providers[name], unit.Workload)
		}
		providers[name] = unit.Workload
	}
	for _, name := range unit.Calls {
		if !f.units.mayCall(unit.Workload, name) {
			f.add("%s is not a consumer of %s", unit.Name, name)
		}
	}
	_, err := transport.Configuration(transport.Server{Installation: "check", Administrator: "k18-setup"},
		[]transport.Unit{f.units.events(unit)})
	if err != nil {
		f.add("%w", err)
	}
}

// door checks that somebody from outside gets only into K01, and that it is clear where. Other is the
// unit that has the same door already.
func (f *faults) door(unit Unit, other string) {
	if unit.Component() != entrance {
		f.add("%s lets in %s from outside, but only K01 may do that", unit.Name, unit.Door)
	}
	if other != "" {
		f.add("%s and %s both let in %s from outside", other, unit.Name, unit.Door)
	}
}

// configuration checks the document that configures a unit here against the contract of the unit.
func (f *faults) configuration(unit Unit) {
	if unit.Configuration == "" {
		return
	}
	if componentOf(unit.Configuration) != unit.Component() {
		f.add("%s has the configuration of another component", unit.Name)
	}
	if err := f.units.contracts[unit.Configuration].CheckDocument(unit.Document); err != nil {
		f.add("tests/configuration.json of %s: %w", unit.Name, err)
	}
}

// programs checks that a unit uses only programs of its component, and that a program has users, a
// companion, and no connections of its own.
func (f *faults) programs(unit Unit) {
	for _, name := range unit.Programs {
		isIt := func(each Unit) bool {
			return each.Workload == name && each.Program != nil && !each.Program.Everyone
		}
		if componentOf(name) != unit.Component() || !slices.ContainsFunc(f.units.Units, isIt) {
			f.add("%s uses %s, which is no program of its component for certain units", unit.Name, name)
		}
	}
	if unit.Program == nil {
		return
	}
	if len(unit.contracts())+len(unit.Programs)+len(unit.Volumes) > 0 || unit.Database ||
		unit.Outside+unit.Door != "" {
		f.add("%s is a program, so nothing but its companion can reach it or be reached by it", unit.Name)
	}
	if len(f.units.Users(unit.Workload)) == 0 {
		f.add("no unit uses the program %s", unit.Name)
	}
	if f.units.Companion == nil {
		f.add("nothing can stand before the program %s", unit.Name)
	}
}

// mayCall reports whether at least one operation of a contract takes calls of a workload.
func (i *Installation) mayCall(workload, name string) bool {
	return slices.ContainsFunc(i.contracts[name].Operations(), func(operation *contract.Operation) bool {
		return operation.AllowsCaller(workload)
	})
}
