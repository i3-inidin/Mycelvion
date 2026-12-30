// Package installation knows the units of the repository and their connections: what every unit says
// about itself (contract k18.unit.v1, ADR-0043) and what the contracts allow.
package installation

import (
	_ "embed"
	"encoding/json/v2"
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
	Volumes   []Volume  `json:"volumes"`
	Instances int       `json:"instances"`
	Outside   string    `json:"outside"`
	// Programs are the workloads of the programs the unit uses.
	Programs []string `json:"programs"`
	// Program is set when the unit is a program that is not ours.
	Program *Program `json:"program"`
	// Companion says that the unit stands before programs and has their names.
	Companion bool `json:"companion"`
}

// Volume is a directory of a unit that outlives its container.
type Volume struct {
	Setting string `json:"setting"`
}

// Program is a program that is not ours, as its description says it has to run.
type Program struct {
	Image       string            `json:"image"`
	User        string            `json:"user"`
	Port        int               `json:"port"`
	Health      string            `json:"health"`
	Arguments   []string          `json:"arguments"`
	Environment map[string]string `json:"environment"`
	Data        string            `json:"data"`
	Temporary   []string          `json:"temporary"`
	Writable    string            `json:"writable"`
	Memory      int               `json:"memory"`
}

// Component returns the number of the component the unit belongs to, e.g. k13.
func (u Unit) Component() string {
	return componentOf(u.Workload)
}

// Places returns a name for every instance of the unit: its workload, or for example k14-1 to k14-3
// when its instances know each other.
func (u Unit) Places() []string {
	if u.Instances == 0 {
		return []string{u.Workload}
	}
	places := make([]string, u.Instances)
	for index := range places {
		places[index] = fmt.Sprintf("%s-%d", u.Workload, index+1)
	}
	return places
}

// UsesEvents reports whether the unit connects to the event transport.
func (u Unit) UsesEvents() bool {
	return u.Publishes != "" || len(u.Follows)+len(u.Watches) > 0
}

// Installation is all units of the repository with the contracts they name.
type Installation struct {
	// Units are in the order of their names. The companion is not one of them, because it runs once
	// for each program and with the name of that.
	Units []Unit
	// Companion is the unit that stands before programs; nil when there is none.
	Companion *Unit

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
		switch {
		case !unit.Companion:
			loaded.Units = append(loaded.Units, unit)
		case loaded.Companion != nil:
			return nil, fmt.Errorf("%s and %s both stand before programs", loaded.Companion.Name, unit.Name)
		default:
			loaded.Companion = &unit
		}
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

// Users returns the workloads that use a program.
func (i *Installation) Users(program string) []string {
	var users []string
	for _, unit := range i.Units {
		if slices.Contains(unit.Programs, program) {
			users = append(users, unit.Workload)
		}
	}
	return users
}

// Edges describes all connections in the order of the units: who calls and follows whom, and which
// contracts nobody provides yet.
func (i *Installation) Edges() string {
	var text strings.Builder
	for _, unit := range i.Units {
		if unit.Program != nil {
			fmt.Fprintf(&text, "%s (%s) is the program %s\n", unit.Name, unit.Workload, unit.Program.Image)
			continue
		}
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
		for _, program := range unit.Programs {
			fmt.Fprintf(&text, "  uses %s\n", program)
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
