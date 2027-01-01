// What one unit says about itself: the file unit.json of its service, or unit.<part>.json for a further unit
// of the same program (contract k18.unit.v1).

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
	Name     string `json:"unit"`
	Workload string `json:"workload"`
	// Part is set for every unit of a program but the first.
	Part     string   `json:"part"`
	Provides []string `json:"provides"`
	Calls    []string `json:"calls"`
	// OneOfSeveral says that other units provide the same contracts, each for another source or protocol.
	OneOfSeveral bool      `json:"one_of_several"`
	Publishes    string    `json:"publishes"`
	Follows      []Subject `json:"follows"`
	Watches      []Subject `json:"watches"`
	// Database says that the unit or the first one of its program has a database, DatabaseOf names the
	// workload of another unit that has it. Keeper follows from both: the workload of the unit whose
	// database this one works with, or nothing.
	Database   bool   `json:"database"`
	DatabaseOf string `json:"database_of"`
	Keeper     string `json:"-"`

	Volumes   []Volume `json:"volumes"`
	Instances int      `json:"instances"`
	Outside   string   `json:"outside"`
	// Door says who comes in from outside; without it nobody does.
	Door string `json:"door"`
	// Configuration is the contract of the document that configures the unit, Document the one that the
	// unit gets in a test installation (Configure).
	Configuration string `json:"configuration"`
	Document      []byte `json:"-"`
	// Senders is set when units connect to this one that only its configuration names.
	Senders *Senders `json:"senders"`
	// Programs are the workloads of the programs the unit uses.
	Programs []string `json:"programs"`
	// Program is set when the unit is a program that is not ours.
	Program *Program `json:"program"`
	// Companion says that the unit stands before programs and has their names.
	Companion bool `json:"companion"`
	// Standalone says that people start the program themselves, outside of the installation.
	Standalone bool `json:"standalone"`
	// ServedBy names the unit that gives out the files of this one, which runs nowhere here.
	ServedBy string `json:"served_by"`

	// service is the directory of the service.
	service string
}

// Volume is a directory of a unit that outlives its container.
type Volume struct {
	Setting string `json:"setting"`
}

// Program is a program that is not ours, as its description says it has to run.
type Program struct {
	Image string `json:"image"`
	User  string `json:"user"`
	Port  int    `json:"port"`
	// Paths are the paths that the program answers at another port.
	Paths       map[string]int    `json:"paths"`
	Health      string            `json:"health"`
	Arguments   []string          `json:"arguments"`
	Environment map[string]string `json:"environment"`
	Data        string            `json:"data"`
	Temporary   []string          `json:"temporary"`
	Writable    string            `json:"writable"`
	Memory      int               `json:"memory"`
	// StartAgain is why the program ends although nothing in it is broken. Without it the end is a fault.
	StartAgain string `json:"start_again"`
	// Everyone says that every unit uses the program, Consumers which units of other components may.
	Everyone  bool     `json:"everyone"`
	Consumers []string `json:"consumers"`
	// Files is the directory in which the program finds the files of its service, Content what they
	// hold, by their paths below that directory. Checks are the commands that say whether they fit.
	Files   string            `json:"files"`
	Content map[string][]byte `json:"-"`
	Checks  [][]string        `json:"checks"`
	// Prepares is what makes the tables of the program before it starts.
	Prepares *Preparation `json:"prepares"`
}

// Preparation is an image and its commands that bring the database of a program to its version.
type Preparation struct {
	Image    string     `json:"image"`
	Commands [][]string `json:"commands"`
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

// contracts returns the names of all contracts of a description.
func (u Unit) contracts() []string {
	names := slices.Concat(u.Provides, u.Calls)
	for _, name := range []string{u.Publishes, u.Configuration} {
		if name != "" {
			names = append(names, name)
		}
	}
	for _, each := range slices.Concat(u.Follows, u.Watches) {
		names = append(names, each.Contract)
	}
	return names
}

// read reads one description and the files that belong to it.
func read(repository fs.FS, name string) (Unit, error) {
	var unit Unit
	text, err := fs.ReadFile(repository, name)
	if err != nil {
		return unit, err
	}
	if err := form.CheckDocument(text); err != nil {
		return unit, err
	}
	if err := json.Unmarshal(text, &unit); err != nil {
		return unit, err
	}
	if path.Base(name) != fileOf(unit.Part) {
		return unit, fmt.Errorf("the description of this part belongs into %s", fileOf(unit.Part))
	}
	unit.service = path.Dir(name)
	if unit.Program != nil && unit.Program.Files != "" {
		unit.Program.Content, err = filesIn(repository, path.Join(unit.service, "files"))
	}
	return unit, err
}

// keeper returns the workload of the unit whose database a unit works with. First has the workload of the
// first unit of its program.
func (u Unit) keeper(first string) string {
	switch {
	case u.DatabaseOf != "":
		return u.DatabaseOf
	case u.Database:
		return first
	}
	return ""
}

// fileOf returns the name of the file that describes a part of a program, or the first unit of it.
func fileOf(part string) string {
	if part == "" {
		return "unit.json"
	}
	return "unit." + part + ".json"
}

// filesIn reads all files below a directory.
func filesIn(repository fs.FS, directory string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(repository, directory, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[strings.TrimPrefix(name, directory+"/")], err = fs.ReadFile(repository, name)
		return err
	})
	return files, err
}

// componentOf returns the number in the name of a unit, a workload or a contract.
func componentOf(name string) string {
	return name[:strings.IndexAny(name+".", ".-")]
}
