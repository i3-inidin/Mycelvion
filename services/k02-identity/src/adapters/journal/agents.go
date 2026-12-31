// What changes of agents lead to (K02 LLD part 5, 4).

package journal

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// OfAgent returns the record of something that has happened to an agent. The agent is as saved, with the
// time of the cut-off.
func OfAgent(agent agents.Definition, happened agents.Event) (Record, error) {
	scopes, err := wire.Canonical(agent.Scopes)
	if err != nil {
		return Record{}, fmt.Errorf("scopes of %s: %w", agent.ID, err)
	}
	fields := map[string]any{
		"agent": agent.ID, "change": happened.Kind,
		"autonomy_ceiling": agent.Ceiling, "scope_hash": wire.SHA256(scopes),
	}
	told := map[string]any{"agent": agent.ID, "area": agent.Area, "state": agent.State}
	if agent.Entry != "" {
		fields["admission"], told["admission_ref"] = agent.Entry, agent.Entry
	}
	if agent.Account != "" {
		fields["service_account"], told["service_account"] = agent.Account, agent.Account
	}
	if happened.Finding != nil {
		fields["review_kind"], fields["review_result"] = happened.Finding.Kind, happened.Finding.Result
	}
	if happened.Reason != "" {
		fields["reason"] = happened.Reason
	}
	events := []Event{{Type: "k02.agent.changed", Data: told, Proven: true}}
	if happened.CutsOff() {
		events = append(events, Event{Type: "k02.revocation", Data: map[string]any{
			"kind": "agent", "id": agent.ID, "revoked_before": agent.RevokedBefore,
		}})
	}
	return Record{Type: "k02.agent", Fields: fields, Others: answering(agent), Events: events}, nil
}

// answering returns who answers for an agent, as personal parts of its entry: one for each person.
func answering(agent agents.Definition) []evidence.Person {
	if agent.Owner == agent.Responsible {
		return []evidence.Person{{Pseudonym: agent.Owner, Fields: map[string]any{
			"owner": agent.Owner, "responsible": agent.Responsible,
		}}}
	}
	return []evidence.Person{
		{Pseudonym: agent.Owner, Fields: map[string]any{"owner": agent.Owner}},
		{Pseudonym: agent.Responsible, Fields: map[string]any{"responsible": agent.Responsible}},
	}
}
