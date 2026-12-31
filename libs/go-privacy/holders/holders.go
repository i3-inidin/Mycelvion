// Package holders is the registry of the components that keep personal data (contract k17.holders.v1,
// K17 LLD 2). K17 asks each of them in every request of a person, and the library of the holders does
// not start in a component that is missing here.
package holders

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

//go:embed generated/k17.holders.v1.json
var generated []byte

var registry = mustRead(generated)

var componentPattern = regexp.MustCompile(`^k[0-9]{2}$`)

// Per says how many rings of a purpose belong to one person.
type Per string

const (
	// PerPerson is one ring.
	PerPerson Per = "person"
	// PerYearAndClass is one ring for every year and retention class of the evidence chain.
	PerYearAndClass Per = "person-year-class"
)

// Ring is a purpose of K18 with keys of one person, which K17 has destroyed for an erasure.
type Ring struct {
	Purpose string `json:"purpose"`
	Per     Per    `json:"per"`
}

// Export is the operation of the holder's own contract that gives K17 the data of a person.
type Export struct {
	Contract  string `json:"contract"`
	Operation string `json:"operation"`
}

// Holder is a component that keeps personal data. The texts are for people.
type Holder struct {
	Component string `json:"component"`
	Holds     string `json:"holds"`
	Access    string `json:"access"`
	Erasure   string `json:"erasure"`
	// Export is nil as long as the contract of the holder has no such operation. The holder cannot
	// confirm then that it has data of a person who asks for access.
	Export *Export `json:"export"`
	Rings  []Ring  `json:"rings"`
	// First says that K17 asks this one before all others in an erasure, because nobody can act under the
	// pseudonym any more after it.
	First bool `json:"first"`
}

// All returns every holder.
func All() []Holder { return slices.Clone(registry) }

// Find returns the holder to which a workload belongs, e.g. k09 for the workload k09-index.
func Find(workload string) (Holder, bool) {
	component, _, _ := strings.Cut(workload, "-")
	for _, each := range registry {
		if each.Component == component {
			return each, true
		}
	}
	return Holder{}, false
}

// mustRead reads the registry in the program; a broken one is a build error.
func mustRead(text []byte) []Holder {
	found, err := read(text)
	if err != nil {
		panic(err)
	}
	return found
}

// read reads a registry and checks it, because a holder that K17 cannot read would be forgotten.
func read(text []byte) ([]Holder, error) {
	var document struct {
		Content struct {
			Holders []Holder `json:"holders"`
		} `json:"content"`
	}
	if err := json.Unmarshal(text, &document); err != nil {
		return nil, fmt.Errorf("registry of holders: %w", err)
	}
	found := document.Content.Holders
	if len(found) == 0 {
		return nil, errors.New("registry of holders: it is empty")
	}
	known := map[string]bool{}
	for _, each := range found {
		if err := each.check(); err != nil {
			return nil, fmt.Errorf("registry of holders, entry %q: %w", each.Component, err)
		}
		if known[each.Component] {
			return nil, fmt.Errorf("registry of holders: %s is there twice", each.Component)
		}
		known[each.Component] = true
	}
	return found, nil
}

// check returns what is wrong with an entry.
func (h Holder) check() error {
	switch {
	case !componentPattern.MatchString(h.Component):
		return errors.New("it is no component")
	case h.Holds == "" || h.Access == "" || h.Erasure == "":
		return errors.New("a text is missing")
	case h.Export != nil && (h.Export.Contract == "" || h.Export.Operation == ""):
		return errors.New("the export is incomplete")
	}
	for _, ring := range h.Rings {
		if !strings.HasPrefix(ring.Purpose, h.Component+".") {
			return fmt.Errorf("the keys of %s are not its own", ring.Purpose)
		}
		if ring.Per != PerPerson && ring.Per != PerYearAndClass {
			return fmt.Errorf("rings of %s per %q", ring.Purpose, ring.Per)
		}
	}
	return nil
}
