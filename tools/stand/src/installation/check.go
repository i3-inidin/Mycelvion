// The rules for descriptions: a connection that no contract allows is a fault, and so is a program that
// nobody uses or that needs more than its companion can give it.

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
		faults.parts(unit)
		faults.database(unit)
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

// parts checks that a further unit of a program can share what it needs with the first one.
func (f *faults) parts(unit Unit) {
	if unit.Part == "" {
		return
	}
	isFirst := func(each Unit) bool { return each.Name == unit.Name && each.Part == "" }
	index := slices.IndexFunc(f.units.Units, isFirst)
	if index < 0 {
		f.add("%s has the part %s, but no first unit", unit.Name, unit.Part)
		return
	}
	first := f.units.Units[index]
	if first.Program != nil {
		f.add("%s is a program that is not ours and has the part %s", unit.Name, unit.Part)
	}
	if unit.Database && !first.Database {
		f.add("the part %s of %s has a database, but its first unit has none", unit.Part, unit.Name)
	}
	if unit.Configuration != "" && unit.Configuration != first.Configuration {
		f.add("the part %s of %s has another configuration than its first unit", unit.Part, unit.Name)
	}
}

// database checks that a unit shares the database of another one only within its component.
func (f *faults) database(unit Unit) {
	has := func(each Unit) bool { return each.Workload == unit.DatabaseOf && each.Keeper == each.Workload }
	if unit.DatabaseOf == "" {
		return
	}
	if componentOf(unit.DatabaseOf) != unit.Component() || !slices.ContainsFunc(f.units.Units, has) {
		f.add("%s works with the database of %s, which is no unit of its component that has one",
			unit.Name, unit.DatabaseOf)
	}
}

// contracts checks what a unit provides, calls and does on the event transport.
func (f *faults) contracts(unit Unit) {
	providers := f.units.providers
	for _, name := range unit.Provides {
		switch {
		case componentOf(name) != unit.Component():
			f.add("%s provides %s of another component", unit.Name, name)
		case len(providers[name]) > 0 && (!unit.OneOfSeveral || !f.several(providers[name][0])):
			f.add("%s is provided by %s and by %s", name, providers[name][0], unit.Workload)
		}
		providers[name] = append(providers[name], unit.Workload)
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

// several reports whether a workload says that others provide the same as it does.
func (f *faults) several(workload string) bool {
	return slices.ContainsFunc(f.units.Units, func(each Unit) bool {
		return each.Workload == workload && each.OneOfSeveral
	})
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

// programs checks that a unit uses only programs of its component and those that name it as a consumer,
// and that a program has users, a companion, and nothing that its companion cannot give it. That is only
// the way to those it calls, and a database.
func (f *faults) programs(unit Unit) {
	for _, name := range unit.Programs {
		isIt := func(each Unit) bool {
			return each.Workload == name && each.Program != nil && !each.Program.Everyone &&
				(each.Component() == unit.Component() || slices.Contains(each.Program.Consumers, unit.Workload))
		}
		if !slices.ContainsFunc(f.units.Units, isIt) {
			f.add("%s uses %s, which is no program that it may name", unit.Name, name)
		}
	}
	if unit.Program == nil {
		return
	}
	if len(unit.contracts()) > len(unit.Calls) || len(unit.Volumes) > 0 || unit.Outside+unit.Door != "" {
		f.add("%s is a program, so all it can do in the installation is to be asked, to call and to have a database",
			unit.Name)
	}
	if len(f.units.Users(unit.Workload)) == 0 {
		f.add("no unit may use the program %s", unit.Name)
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
