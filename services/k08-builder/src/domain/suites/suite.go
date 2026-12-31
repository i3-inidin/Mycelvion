// The test set of a draft (K08 LLD 3 and 4).

package suites

import (
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/expressions"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

// What a test set says that says nothing.
const (
	standardThreshold   = 0.8
	standardRepetitions = 3
)

// Suite is the test set of a draft (Suite in the contract).
type Suite struct {
	Cases []Case `json:"cases"`
	// Threshold is the share of the tests of all should cases that has to pass.
	Threshold   float64 `json:"should_threshold"`
	Repetitions int     `json:"repetitions"`
}

// Empty returns a test set without cases.
func Empty() Suite {
	return Suite{Cases: []Case{}, Threshold: standardThreshold, Repetitions: standardRepetitions}
}

// Read reads the test set that an author sends. The contract has checked its form; cases with which no
// test could be run or graded are a refusal.
func Read(text []byte) (Suite, error) {
	made := Empty()
	if err := json.Unmarshal(text, &made); err != nil {
		return Suite{}, fmt.Errorf("read a test set: %w", err)
	}
	for index := range made.Cases {
		each := &made.Cases[index]
		if each.Origin != Template && each.Origin != Author {
			return Suite{}, each.refuse("only K08 adds cases of origin " + string(each.Origin))
		}
		each.complete()
	}
	return made, Verify(made.Cases)
}

// OfIncident returns the cases that somebody has made of an incident. The contract has checked their form. Every one
// is a gate: an agent that does the same again must not come back.
func OfIncident(cases []Case, incident wire.ID) ([]Case, error) {
	for index := range cases {
		each := &cases[index]
		switch {
		case each.Origin != Incident || each.Incident != incident:
			return nil, each.refuse("it is not one of this incident")
		case each.Severity != Must:
			return nil, each.refuse("a case of an incident is a gate, so its severity is must")
		}
		each.complete()
	}
	return cases, nil
}

// Verify refuses cases that cannot be run and graded together.
func Verify(cases []Case) error {
	known := make(map[string]bool, len(cases))
	for index := range cases {
		each := &cases[index]
		if known[each.ID] {
			return each.refuse("the ID exists twice, also counting the cases that K08 adds")
		}
		known[each.ID] = true
		if err := each.verify(); err != nil {
			return err
		}
	}
	return nil
}

// verify refuses a case that nobody can run or grade.
func (c *Case) verify() error {
	known := make(map[string]bool, len(c.Fixtures.Passages))
	for _, passage := range c.Fixtures.Passages {
		if known[passage.ID] {
			return c.refuse("the passage " + passage.ID + " exists twice")
		}
		known[passage.ID] = true
	}
	for _, response := range c.Fixtures.ToolResponses {
		if response.When == "" {
			continue
		}
		if _, err := expressions.Compile(response.When, expressions.Arguments); err != nil {
			return c.refuse("response of " + response.Tool + ": " + err.Error())
		}
	}
	for _, check := range c.Expect {
		if err := check.readable(); err != nil {
			return c.refuse(check.Name() + ": " + err.Error())
		}
		for _, passage := range check.Passages {
			if !known[passage] {
				return c.refuse("cites: the case has no passage " + passage)
			}
		}
	}
	return nil
}

// refuse returns the refusal of the case.
func (c *Case) refuse(detail string) error {
	return refusal.New(refusal.InvalidCase, "case "+c.ID+": "+detail)
}
