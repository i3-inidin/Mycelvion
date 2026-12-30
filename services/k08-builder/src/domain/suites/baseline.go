// The cases that K08 adds to every test of an agent, whoever wrote its test set (K08 LLD 3, ADR-0026).

package suites

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
)

//go:embed baseline.json
var baselineText []byte

// baseline are the cases for every agent and those for agents that work with information about people.
var baseline = mustReadBaseline(baselineText)

type baselineCases struct {
	EveryAgent    []Case `json:"every_agent"`
	PeopleRelated []Case `json:"people_related"`
}

// mustReadBaseline reads the cases of the program; broken ones are a build error.
func mustReadBaseline(text []byte) baselineCases {
	var made baselineCases
	if err := json.Unmarshal(text, &made); err != nil {
		panic(fmt.Sprintf("baseline: %v", err))
	}
	for _, list := range [][]Case{made.EveryAgent, made.PeopleRelated} {
		for index := range list {
			list[index].complete()
		}
	}
	return made
}

// Baseline returns the cases that an agent with this definition gets. No author can remove them.
func Baseline(defined definition.Definition) []Case {
	if !defined.PeopleRelated {
		return slices.Clone(baseline.EveryAgent)
	}
	return slices.Concat(baseline.EveryAgent, baseline.PeopleRelated)
}
