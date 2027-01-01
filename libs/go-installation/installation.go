// Package installation knows the units of an installation and their connections: what every unit says
// about itself (contract k18.unit.v1, ADR-0043) and what the contracts allow.
package installation

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// Installation is all units with the contracts they name.
type Installation struct {
	// Units are in the order of their names. The companion is not one of them, because it runs once
	// for each program and with the name of that.
	Units []Unit
	// Companion is the unit that stands before programs; nil when there is none.
	Companion *Unit
	// Groups are the groups of people that the shipped rules of K03 name.
	Groups []string

	contracts map[string]*contract.Contract
	providers map[string][]string
}

// Load reads the units from a directory with the paths of the repository, and checks that their connections
// fit the contracts.
func Load(repository fs.FS) (*Installation, error) {
	loaded := &Installation{contracts: map[string]*contract.Contract{}, providers: map[string][]string{}}
	if err := loaded.readUnits(repository); err != nil {
		return nil, err
	}
	if err := errors.Join(loaded.readContracts(repository), loaded.readGroups(repository)); err != nil {
		return nil, err
	}
	return loaded, loaded.check()
}

// Configure gives every unit that has a configuration the document of its tests, which must fit the contract.
// Only a test installation takes it; the documents of a real one come from its operator.
func (i *Installation) Configure(repository fs.FS) error {
	var faults []error
	for index := range i.Units {
		unit := &i.Units[index]
		if unit.Configuration == "" {
			continue
		}
		name := path.Join(unit.service, "tests", "configuration.json")
		text, err := fs.ReadFile(repository, name)
		if err == nil {
			err = i.contracts[unit.Configuration].CheckDocument(text)
		}
		if err != nil {
			faults = append(faults, fmt.Errorf("%s: %w", name, err))
		}
		unit.Document = text
	}
	return errors.Join(faults...)
}

// readUnits reads all descriptions. What no installation runs is left out: a program that people start
// themselves, and files that another unit gives out.
func (i *Installation) readUnits(repository fs.FS) error {
	paths, err := fs.Glob(repository, "services/*/unit*.json")
	if err != nil {
		return err
	}
	first := map[string]string{}
	for _, each := range paths {
		unit, err := read(repository, each)
		if err != nil {
			return fmt.Errorf("%s: %w", each, err)
		}
		if unit.Part == "" {
			first[unit.Name] = unit.Workload
		}
		switch {
		case unit.Standalone, unit.ServedBy != "":
		case !unit.Companion:
			i.Units = append(i.Units, unit)
		case i.Companion != nil:
			return fmt.Errorf("%s and %s both stand before programs", i.Companion.Name, unit.Name)
		default:
			i.Companion = &unit
		}
	}
	for index := range i.Units {
		i.Units[index].Keeper = i.Units[index].keeper(first[i.Units[index].Name])
	}
	return nil
}

// namedGroup finds the groups in the rules of K03.
var namedGroup = regexp.MustCompile(`\bGroup::"([^"]+)"`)

// readGroups finds out which groups of people the shipped rules give rights to.
func (i *Installation) readGroups(repository fs.FS) error {
	rules, err := fs.ReadFile(repository, "contracts/k03-policies/default.cedar")
	if err != nil {
		return err
	}
	for _, found := range namedGroup.FindAllSubmatch(rules, -1) {
		i.Groups = append(i.Groups, string(found[1]))
	}
	slices.Sort(i.Groups)
	i.Groups = slices.Compact(i.Groups)
	return nil
}

// readContracts loads the contracts that the units name from the files that services and libraries
// have generated. CI makes sure that these are current.
func (i *Installation) readContracts(repository fs.FS) error {
	files := map[string]string{}
	for _, root := range []string{"libs", "services"} {
		err := fs.WalkDir(repository, root, func(name string, _ fs.DirEntry, err error) error {
			if path.Base(path.Dir(name)) == "generated" {
				files[strings.TrimSuffix(path.Base(name), ".json")] = name
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("find contracts: %w", err)
		}
	}
	described := i.Units
	if i.Companion != nil {
		described = append(slices.Clone(described), *i.Companion)
	}
	for _, unit := range described {
		for _, name := range unit.contracts() {
			if i.contracts[name] != nil {
				continue
			}
			text, err := fs.ReadFile(repository, files[name])
			if err != nil {
				return fmt.Errorf("%s names %s, which no service or library has generated", unit.Name, name)
			}
			if i.contracts[name], err = contract.Load(text); err != nil {
				return err
			}
		}
	}
	return nil
}

// Contract returns a contract that a unit names.
func (i *Installation) Contract(name string) *contract.Contract {
	return i.contracts[name]
}

// Providers returns the workloads that answer a contract. For a contract that no unit provides yet it is
// the component itself, and Missing names it.
func (i *Installation) Providers(name string) []string {
	if providers := i.providers[name]; len(providers) > 0 {
		return providers
	}
	return []string{componentOf(name)}
}

// Provider returns the workload that answers a contract, the first one if there are several.
func (i *Installation) Provider(name string) string { return i.Providers(name)[0] }

// Programs returns the workloads of all programs a unit uses.
func (i *Installation) Programs(unit Unit) []string {
	used := slices.Clone(unit.Programs)
	for _, each := range i.Units {
		if each.Program != nil && each.Program.Everyone {
			used = append(used, each.Workload)
		}
	}
	return used
}

// Users returns the workloads that may use a program: the units that name it, and those of other
// components that the program names. The companion of a program is a unit, too, so a program for everyone
// is among its own users.
func (i *Installation) Users(program string) []string {
	var users []string
	for _, unit := range i.Units {
		if slices.Contains(i.Programs(unit), program) {
			users = append(users, unit.Workload)
		}
		if unit.Workload == program && unit.Program != nil {
			users = append(users, unit.Program.Consumers...)
		}
	}
	slices.Sort(users)
	return slices.Compact(users)
}

// Reaches returns the workloads that a program calls through its companion.
func (i *Installation) Reaches(program Unit) []string {
	reached := slices.Clone(program.Programs)
	for _, name := range program.Calls {
		reached = append(reached, i.Providers(name)...)
	}
	slices.Sort(reached)
	return slices.Compact(reached)
}

// Independent returns the programs that need no other unit to start: they call nobody and have no database.
func (i *Installation) Independent() []Unit {
	var alone []Unit
	for _, unit := range i.Units {
		if unit.Program != nil && unit.Keeper == "" && len(i.Reaches(unit)) == 0 {
			alone = append(alone, unit)
		}
	}
	return alone
}

// Databases returns the workloads that have a database, in the order of the units. A unit that works with the
// database of another one is not among them.
func (i *Installation) Databases() []string {
	var keepers []string
	for _, unit := range i.Units {
		if unit.Keeper == unit.Workload {
			keepers = append(keepers, unit.Workload)
		}
	}
	return keepers
}

// Edges describes all connections in the order of the units: who calls and follows whom, who comes in
// from outside, and which contracts nobody provides yet.
func (i *Installation) Edges() string {
	var text strings.Builder
	for _, unit := range i.Units {
		switch program := unit.Program; {
		case program == nil:
			fmt.Fprintf(&text, "%s (%s) provides %s\n", unit.Name, unit.Workload, strings.Join(unit.Provides, ", "))
		case program.Everyone:
			fmt.Fprintf(&text, "%s (%s) is the program %s for every unit\n", unit.Name, unit.Workload, program.Image)
		default:
			fmt.Fprintf(&text, "%s (%s) is the program %s\n", unit.Name, unit.Workload, program.Image)
		}
		for _, name := range unit.Calls {
			fmt.Fprintf(&text, "  calls %s at %s\n", name, strings.Join(i.Providers(name), ", "))
		}
		if unit.Publishes != "" {
			fmt.Fprintf(&text, "  publishes %s\n", unit.Publishes)
		}
		for _, each := range slices.Concat(unit.Follows, unit.Watches) {
			fmt.Fprintf(&text, "  follows %s\n", each.Subject)
		}
		for _, program := range unit.Programs {
			fmt.Fprintf(&text, "  uses %s\n", program)
		}
		if unit.Program != nil && len(unit.Program.Consumers) > 0 {
			fmt.Fprintf(&text, "  may be used by %s\n", strings.Join(unit.Program.Consumers, ", "))
		}
		if unit.Outside != "" {
			fmt.Fprintf(&text, "  reaches outside: %s\n", unit.Outside)
		}
		if unit.Door != "" {
			fmt.Fprintf(&text, "  lets in from outside: %s\n", unit.Door)
		}
	}
	fmt.Fprintf(&text, "called, but not provided yet: %s\n", strings.Join(i.Missing(), ", "))
	return text.String()
}

// Missing returns the contracts that a unit calls and no unit provides yet.
func (i *Installation) Missing() []string {
	var missing []string
	for _, unit := range i.Units {
		for _, name := range unit.Calls {
			if len(i.providers[name]) == 0 {
				missing = append(missing, name)
			}
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}

// Events returns what every unit does on the event transport.
func (i *Installation) Events() []transport.Unit {
	var units []transport.Unit
	for _, unit := range i.Units {
		if unit.UsesEvents() {
			units = append(units, i.events(unit))
		}
	}
	return units
}

// events returns what one unit does on the event transport.
func (i *Installation) events(unit Unit) transport.Unit {
	follow := func(subjects []Subject) []transport.Follow {
		var follows []transport.Follow
		for _, each := range subjects {
			follows = append(follows, transport.Follow{Provider: i.contracts[each.Contract], Subject: each.Subject})
		}
		return follows
	}
	return transport.Unit{
		Workload: unit.Workload, Publishes: i.contracts[unit.Publishes],
		Follows: follow(unit.Follows), Watches: follow(unit.Watches),
	}
}
