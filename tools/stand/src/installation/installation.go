// Package installation knows the units of the repository and their connections: what every unit says
// about itself (contract k18.unit.v1, ADR-0043) and what the contracts allow.
package installation

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

//go:embed generated/k18.unit.v1.json
var formText []byte

var form = contract.MustLoad(formText)

// Subject is one subject of an event contract.
type Subject struct {
	Contract string `json:"contract"`
	Subject  string `json:"subject"`
}

// Unit is what a unit says about itself.
type Unit struct {
	Name      string    `json:"unit"`
	Workload  string    `json:"workload"`
	Provides  []string  `json:"provides"`
	Calls     []string  `json:"calls"`
	Publishes string    `json:"publishes"`
	Follows   []Subject `json:"follows"`
	Watches   []Subject `json:"watches"`
	Database  bool      `json:"database"`
	Outside   string    `json:"outside"`
}

// Component returns the number of the component the unit belongs to, e.g. k13.
func (u Unit) Component() string {
	return componentOf(u.Name)
}

// UsesEvents reports whether the unit connects to the event transport.
func (u Unit) UsesEvents() bool {
	return u.Publishes != "" || len(u.Follows)+len(u.Watches) > 0
}

// Installation is all units of the repository with the contracts they name.
type Installation struct {
	// Units are in the order of their names.
	Units []Unit

	contracts map[string]*contract.Contract
	providers map[string]string
}

// Load reads the units of a repository and checks that their connections fit the contracts.
func Load(repository fs.FS) (*Installation, error) {
	loaded := &Installation{contracts: map[string]*contract.Contract{}, providers: map[string]string{}}
	paths, err := fs.Glob(repository, "services/*/unit.json")
	if err != nil {
		return nil, err
	}
	for _, each := range paths {
		unit, err := read(repository, each)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", each, err)
		}
		loaded.Units = append(loaded.Units, unit)
	}
	if err := loaded.readContracts(repository); err != nil {
		return nil, err
	}
	return loaded, loaded.check()
}

// read reads one description.
func read(repository fs.FS, name string) (Unit, error) {
	var unit Unit
	text, err := fs.ReadFile(repository, name)
	if err != nil {
		return unit, err
	}
	if err := form.CheckDocument(text); err != nil {
		return unit, err
	}
	return unit, json.Unmarshal(text, &unit)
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
	for _, unit := range i.Units {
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

// contracts returns the names of all contracts of a description.
func (u Unit) contracts() []string {
	names := slices.Concat(u.Provides, u.Calls)
	if u.Publishes != "" {
		names = append(names, u.Publishes)
	}
	for _, each := range slices.Concat(u.Follows, u.Watches) {
		names = append(names, each.Contract)
	}
	return names
}

// check reports every connection that the contracts do not allow.
func (i *Installation) check() error {
	var faults []error
	fault := func(format string, arguments ...any) { faults = append(faults, fmt.Errorf(format, arguments...)) }
	workloads := map[string]string{}
	for _, unit := range i.Units {
		if other := workloads[unit.Workload]; other != "" {
			fault("%s and %s have the same workload", other, unit.Name)
		}
		workloads[unit.Workload] = unit.Name
		if componentOf(unit.Workload) != unit.Component() {
			fault("%s has the workload of another component", unit.Name)
		}
		for _, name := range unit.Provides {
			switch {
			case componentOf(name) != unit.Component():
				fault("%s provides %s of another component", unit.Name, name)
			case i.providers[name] != "":
				fault("%s is provided by %s and by %s", name, i.providers[name], unit.Workload)
			}
			i.providers[name] = unit.Workload
		}
		for _, name := range unit.Calls {
			if !i.mayCall(unit.Workload, name) {
				fault("%s is not a consumer of %s", unit.Name, name)
			}
		}
		if _, err := transport.Configuration(transport.Server{Installation: "check", Administrator: "k18-setup"},
			[]transport.Unit{i.events(unit)}); err != nil {
			fault("%w", err)
		}
	}
	return errors.Join(faults...)
}

// mayCall reports whether at least one operation of a contract takes calls of a workload.
func (i *Installation) mayCall(workload, name string) bool {
	return slices.ContainsFunc(i.contracts[name].Operations(), func(operation *contract.Operation) bool {
		return operation.AllowsCaller(workload)
	})
}

// Contract returns a contract that a unit names.
func (i *Installation) Contract(name string) *contract.Contract {
	return i.contracts[name]
}

// Provider returns the workload that answers a contract. For a contract that no unit provides yet it
// is the component itself, and Missing names it.
func (i *Installation) Provider(name string) string {
	if provider := i.providers[name]; provider != "" {
		return provider
	}
	return componentOf(name)
}

// Edges describes all connections in the order of the units: who calls and follows whom, and which
// contracts nobody provides yet.
func (i *Installation) Edges() string {
	var text strings.Builder
	for _, unit := range i.Units {
		fmt.Fprintf(&text, "%s (%s) provides %s\n", unit.Name, unit.Workload, strings.Join(unit.Provides, ", "))
		for _, name := range unit.Calls {
			fmt.Fprintf(&text, "  calls %s at %s\n", name, i.Provider(name))
		}
		if unit.Publishes != "" {
			fmt.Fprintf(&text, "  publishes %s\n", unit.Publishes)
		}
		for _, each := range slices.Concat(unit.Follows, unit.Watches) {
			fmt.Fprintf(&text, "  follows %s\n", each.Subject)
		}
		if unit.Outside != "" {
			fmt.Fprintf(&text, "  reaches outside: %s\n", unit.Outside)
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
			if i.providers[name] == "" {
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

// componentOf returns the number in the name of a unit, a workload or a contract.
func componentOf(name string) string {
	return name[:strings.IndexAny(name+".", ".-")]
}
