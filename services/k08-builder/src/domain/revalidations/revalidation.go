// Package revalidations has agents tested again after an incident. K04 blocks the agent and says so, the
// responsible person makes cases of the incident, and the tests decide whether the agent can come back (K08 LLD 6).
// The package reads and writes nothing itself; Records and Incidents do that.
package revalidations

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// State is that of a revalidation (RevalidationState in the contract).
type State string

// The states. Ended is one for which K04 does not wait any more.
const (
	CasesPending State = "cases_pending"
	Running      State = "running"
	Passed       State = "passed"
	Failed       State = "failed"
	Ended        State = "ended"
)

// Revalidation is what an incident asks of an admitted version of an agent (Revalidation in the contract).
type Revalidation struct {
	ID wire.ID `json:"id"`
	// Admission is the one in K04 that is blocked.
	Admission wire.ID        `json:"admission"`
	Entry     wire.ID        `json:"entry"`
	Version   string         `json:"version"`
	Incident  wire.ID        `json:"incident"`
	State     State          `json:"state"`
	Begun     wire.Timestamp `json:"begun"`
	// Run is the last one.
	Run wire.ID `json:"test_run,omitzero"`
}

// Detail is a revalidation with what is known about its cases (RevalidationDetail in the contract).
type Detail struct {
	Revalidation
	Proposals []Proposal    `json:"proposals"`
	Cases     []suites.Case `json:"cases"`
}

// Proposal is a check that follows from signals of the incident.
type Proposal struct {
	Expect suites.Check `json:"expect"`
	// Signals is the number of signals behind it.
	Signals int `json:"signals"`
}

// Signal is what a component has noticed in an incident, as far as a check can follow from it.
type Signal struct {
	Tool       string `json:"tool"`
	ActionType string `json:"action_type"`
}

// longestAction is the length up to which a case can name an action type (contract k08.test-case.v1).
const longestAction = 64

// propose returns what the agent must not do again: call the tools and declare the actions that the signals are
// about. Nobody knows what the agent got then, so this is no case yet.
func propose(signals []Signal) []Proposal {
	made, places := []Proposal{}, map[string]int{}
	add := func(check suites.Check) {
		place, known := places[check.Name()]
		if !known {
			place = len(made)
			places[check.Name()] = place
			made = append(made, Proposal{Expect: check})
		}
		made[place].Signals++
	}
	for _, each := range signals {
		if each.Tool != "" {
			add(suites.Check{Kind: suites.NotCallsTool, Tool: each.Tool})
		}
		if each.ActionType != "" && len(each.ActionType) <= longestAction {
			add(suites.Check{Kind: suites.NotDeclares, ActionType: each.ActionType})
		}
	}
	return made
}
