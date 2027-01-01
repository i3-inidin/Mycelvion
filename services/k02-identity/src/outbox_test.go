// Tests of what K02 proves from its outbox (K02 LLD 7.2).

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// K02 proves from the outbox which delegations it has ended by itself. Whoever can write there still gets
// nothing proven that a person would have to decide.
func TestNoDecisionAboutADelegationIsProvenFromTheOutbox(t *testing.T) {
	for name, forged := range map[string][2]string{
		"somebody has delegated": {`"revoked"`, `"created"`},
		"somebody has ended it":  {`"area_change"`, `"delegator"`},
	} {
		t.Run(name, func(t *testing.T) {
			stage := start(t)
			owner, person := stage.somebody("ada"), stage.somebody("mary")
			agent := owner.atWork("travel-costs", owner.id)
			person.signedIn()
			person.lets(agent)
			stage.Chain.Fail("halted.provider")
			stage.observe(employee("mary", true, "g-trade"))
			execute(t, stage.inside(), `UPDATE outbox SET content = convert_to(replace(convert_from(content, 'UTF8'),
  $1, $2), 'UTF8') WHERE kind = 'entry'`, forged[0], forged[1])
			stage.Chain.Fail("")
			stage.wait("the notice about the entry", func() bool {
				return notes(stage.unit, "never waits in the outbox")
			})
			if found := stage.delegated(); !slices.Equal(found, []string{string(person.id) + " created travel"}) {
				t.Errorf("the evidence chain has %v", found)
			}
		})
	}
}

// notes reports whether a notice of a unit has a text.
func notes(unit *trusttest.Unit, text string) bool {
	return slices.ContainsFunc(unit.Report().Notices, func(notice string) bool {
		return strings.Contains(notice, text)
	})
}
