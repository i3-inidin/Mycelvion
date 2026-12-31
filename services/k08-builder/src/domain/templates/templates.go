// Package templates has the agents that many organisations need, each as a definition with its tests (K08 LLD
// 3.1). They are part of the program. A template names no models, and what has another name in every installation
// stands in its text as the name of a need in braces, e.g. {library}.
package templates

import (
	"cmp"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

//go:embed *.json
var files embed.FS

// shipped are the templates in the order of their IDs.
var shipped = mustRead(files)

// Need is a tool or a knowledge space without which a template does not work (Need in the contract).
type Need struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

// Summary is what people see of a template before they begin with it (Template in the contract).
type Summary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Needs       []Need `json:"needs"`
	Cases       int    `json:"cases"`
	// Hidden is the number of cases that nobody may see. There are none: everybody can read this program.
	Hidden int `json:"hidden_cases"`
}

// template is a file of this package.
type template struct {
	Summary
	Manifest jsontext.Value `json:"manifest"`
	Suite    jsontext.Value `json:"suite"`
}

// mustRead reads the templates of the program; a broken one is a build error.
func mustRead(files embed.FS) []template {
	entries, err := files.ReadDir(".")
	if err != nil {
		panic(fmt.Sprintf("templates: %v", err))
	}
	read := make([]template, len(entries))
	for index, entry := range entries {
		text, err := files.ReadFile(entry.Name())
		if err == nil {
			err = json.Unmarshal(text, &read[index])
		}
		if err != nil {
			panic(fmt.Sprintf("template %s: %v", entry.Name(), err))
		}
		tests, err := suites.Read(read[index].Suite)
		if err != nil {
			panic(fmt.Sprintf("template %s: %v", entry.Name(), err))
		}
		read[index].Cases = len(tests.Cases)
	}
	slices.SortFunc(read, func(a, b template) int { return cmp.Compare(a.ID, b.ID) })
	return read
}

// All returns the templates in the order of their IDs.
func All() []Summary {
	all := make([]Summary, len(shipped))
	for index, each := range shipped {
		all[index] = each.Summary
	}
	return all
}

// Begin returns the definition and the test set of a template for an installation. Names are the subjects that its
// needs have in K04; the contract has checked their form.
func Begin(id string, names map[string]string) (jsontext.Value, suites.Suite, error) {
	place := slices.IndexFunc(shipped, func(each template) bool { return each.ID == id })
	if place < 0 {
		return nil, suites.Suite{}, refusal.New(refusal.InvalidRequest, "template: there is none with this ID")
	}
	chosen := shipped[place]
	replacer, err := chosen.names(names)
	if err != nil {
		return nil, suites.Suite{}, err
	}
	tests, err := suites.Read([]byte(replacer.Replace(string(chosen.Suite))))
	return jsontext.Value(replacer.Replace(string(chosen.Manifest))), tests, err
}

// names returns what puts the names of an installation into the text of the template. Every need has to have one:
// the draft would name something else otherwise that the installation does not have.
func (t *template) names(names map[string]string) (*strings.Replacer, error) {
	pairs := make([]string, 0, 2*len(t.Needs))
	for _, need := range t.Needs {
		name, given := names[need.Name]
		if !given {
			return nil, refusal.New(refusal.InvalidRequest, "names: the template needs one for "+need.Name)
		}
		pairs = append(pairs, "{"+need.Name+"}", name)
	}
	if len(names) != len(t.Needs) {
		return nil, refusal.New(refusal.InvalidRequest, "names: there are more than the template needs")
	}
	return strings.NewReplacer(pairs...), nil
}
