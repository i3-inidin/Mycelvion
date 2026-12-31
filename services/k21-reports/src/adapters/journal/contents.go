// What entries and events say about incidents and rules.

package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// The types of entries that K21 writes.
const (
	incidentEntry = "k21.incident"
	ruleEntry     = "k21.rule"
	erasureEntry  = "k21.erasure"
)

// eventTypes has the events for changes. Of any other change only the evidence chain has to know.
var eventTypes = map[incidents.What]string{
	incidents.WasOpened: "k21.incident.opened", incidents.WasEscalated: "k21.incident.escalated",
	incidents.HadConsequence: "k21.incident.consequence", incidents.WasClosed: "k21.incident.closed",
}

// fieldsOf returns the fields of the entry about a change. None of them names a person.
func fieldsOf(incident incidents.Incident, change incidents.Change) map[string]any {
	made := map[string]any{"change": change.What}
	about(made, incident)
	if taken := change.Taken; change.What == incidents.HadConsequence {
		made["consequence"], made["state"] = taken.Consequence, taken.State
		add(made, "rule", taken.Rule)
		add(made, "halt", string(taken.Halt))
		add(made, "code", taken.Code)
	}
	if change.What == incidents.WasClosed {
		made["resolution"] = incident.Resolution
	}
	if len(change.Signals) > 0 {
		behind := make([]string, len(change.Signals))
		for index, each := range change.Signals {
			behind[index] = each.Form()
		}
		made["signals"] = behind
	}
	return made
}

// newsOf returns the event about a change, or nil if there is none.
func newsOf(incident incidents.Incident, change incidents.Change) *news {
	kind, told := eventTypes[change.What]
	taken := change.Taken
	if !told || taken.State == incidents.Requested && !asks(taken) {
		return nil
	}
	made := &news{Type: kind, Data: map[string]any{}}
	about(made.Data, incident)
	add(made.Data, "area", string(incident.Area))
	if change.What == incidents.WasClosed {
		made.Data["resolution"] = incident.Resolution
	}
	if change.What != incidents.HadConsequence {
		return made
	}
	made.Data["id"], made.Data["consequence"], made.Data["state"] = taken.ID, taken.Consequence, taken.State
	add(made.Data, "scope", string(taken.Scope))
	add(made.Data, "target", taken.Target)
	add(made.Data, "entry", string(taken.Entry))
	add(made.Data, "halt", string(taken.Halt))
	if taken.Consequence == rules.Notify {
		made.Notification = taken.ID
		made.Data["people"] = append([]wire.Pseudonym{}, incident.Owners...)
		made.Data["operations"] = incident.ForOperations()
	}
	return made
}

// asks reports whether an event asks somebody for a consequence: K01 for a notification, and K04 for a
// revalidation as soon as it is known which entry it is about. A halt is ordered at K14 by a call.
func asks(taken incidents.Taken) bool {
	return taken.Consequence == rules.Notify || taken.Consequence == rules.Revalidate && taken.Entry != ""
}

// about adds what an incident is about.
func about(made map[string]any, incident incidents.Incident) {
	made["incident"], made["kind"], made["severity"] = incident.ID, incident.Kind, incident.Severity
	add(made, "agent", string(incident.Agent))
	add(made, "tool", incident.Tool)
	add(made, "action_type", incident.ActionType)
}

// add adds a member unless it is empty.
func add(made map[string]any, name, value string) {
	if value != "" {
		made[name] = value
	}
}

// Rules proves which versions of rules begin or retire, all of them or none.
func (j *Journal) Rules(ctx context.Context, changes []rules.InForce) error {
	entries := make([]evidence.Entry, len(changes))
	for index, each := range changes {
		content, err := wire.Canonical(each.Rule)
		if err != nil {
			return err
		}
		entries[index] = evidence.Entry{Type: ruleEntry, Fields: map[string]any{
			"rule": each.Rule.ID, "version": each.Version, "state": each.State, "origin": each.Origin,
			"content_hash": wire.SHA256(content),
		}}
	}
	_, err := j.chain.WriteAll(ctx, entries)
	return err
}

// Erased implements datarequests.Proofs. The entry names the request and not the person.
func (j *Journal) Erased(ctx context.Context, request wire.ID, erased personal.Erased) (wire.EvidenceRef, error) {
	fields := map[string]any{"request": request, "answers": erased.Answers}
	for name, taken := range map[string][]wire.ID{
		"reports": erased.Reports, "notes": erased.Notes,
		"incidents": erased.Incidents, "obligations": erased.Obligations,
	} {
		if len(taken) > 0 {
			fields[name] = taken
		}
	}
	return j.chain.Write(ctx, evidence.Entry{Type: erasureEntry, Fields: fields})
}
