// How an incident takes a signal, and what follows from it.

package incidents

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// noTarget is the code of a consequence whose signal does not name what to halt.
const noTarget = "k21.invalid.target"

// What says what happened to an incident.
type What string

// What can happen, with the words of the evidence type k21.incident.
const (
	WasOpened       What = "opened"
	WasReported     What = "reported"
	WasEscalated    What = "escalated"
	WasAcknowledged What = "acknowledged"
	HadConsequence  What = "consequence"
	WasClosed       What = "closed"
)

// Change is one thing that happened to an incident: everybody else hears of it, and it is proven.
type Change struct {
	What What
	// Taken is the consequence of HadConsequence.
	Taken Taken
	// Signals is the evidence of the signal that led to it.
	Signals []wire.EvidenceRef
}

// Begin returns the incident that a signal opens, before the rules have said something.
func Begin(signal signals.Signal, answers Answerable, now time.Time) Incident {
	made := Incident{
		ID: wire.NewID(), Kind: signal.Kind, Severity: rules.Low, Subject: signal.Subject, State: Open,
		Owners: answers.People, OwnersUnknown: answers.Unknown, Opened: wire.At(now),
	}
	if answers.Area != "" {
		made.Area = answers.Area
	}
	return made
}

// Take returns the incident after one more signal, and what happened to it. An incident without
// signals is opened by it.
func (i Incident) Take(signal signals.Signal, outcome rules.Outcome, now time.Time) (Incident, []Change) {
	opens, rises := i.Signals == 0, outcome.Severity.Above(i.Severity)
	i.Subject = i.Common(signal.Subject)
	i.Signals++
	if signal.Time.After(i.LastSignal.Time) { // signals of two components can come in another order
		i.LastSignal = signal.Time
	}
	i.Consequences = slices.Clone(i.Consequences)
	i.Watching = union(i.Watching, outcome.Watching)
	if rises {
		i.Severity = outcome.Severity
	}
	var changes []Change
	switch {
	case opens:
		changes = append(changes, Change{What: WasOpened, Signals: signal.Evidence})
	case rises:
		changes = append(changes, Change{What: WasEscalated, Signals: signal.Evidence})
	}
	for _, reaction := range outcome.Reactions {
		made := follow(reaction, signal.Subject, now)
		if i.needs(made, rises) {
			i.Consequences = append(i.Consequences, made)
			changes = append(changes, Change{What: HadConsequence, Taken: made, Signals: signal.Evidence})
		}
	}
	return i, changes
}

// follow returns the consequence that a rule asks for. Without a target it has failed already.
func follow(reaction rules.Reaction, subject signals.Subject, now time.Time) Taken {
	made := Taken{
		ID: wire.NewID(), Consequence: reaction.Consequence, State: Requested, Rule: reaction.Rule,
		Scope: reaction.Scope, Created: wire.At(now),
	}
	if made.Consequence == rules.Notify {
		return made
	}
	if made.Consequence == rules.Revalidate {
		made.Scope = signals.Agent
	}
	if made.Target = subject.Get(made.Scope); made.Target == "" {
		made.State, made.Code = Failed, noTarget
	}
	return made
}

// needs reports whether a consequence is new for the incident. People are told again when the severity
// rises; everything else follows once for each target, and again only after the earlier one has ended.
func (i Incident) needs(made Taken, rises bool) bool {
	if made.Consequence == rules.Notify && rises {
		return true
	}
	return !i.has(func(each Taken) bool { return each.same(made) && each.State != Ended })
}

// Answered returns the incident after K02 or K04 has said who answers for it. If somebody was to be told
// of it before, these people hear of it now.
func (i Incident) Answered(answers Answerable, now time.Time) (Incident, []Change) {
	fresh := slices.ContainsFunc(answers.People, func(each wire.Pseudonym) bool {
		return !slices.Contains(i.Owners, each)
	})
	i.Owners, i.OwnersUnknown = answers.People, false
	if answers.Area != "" {
		i.Area = answers.Area
	}
	rule := ""
	for _, each := range i.Consequences {
		if each.Consequence == rules.Notify {
			rule = each.Rule
		}
	}
	if rule == "" || !fresh || i.State == Closed {
		return i, nil
	}
	made := Taken{
		ID: wire.NewID(), Consequence: rules.Notify, State: Requested, Rule: rule, Created: wire.At(now),
	}
	i.Consequences = append(slices.Clone(i.Consequences), made)
	return i, []Change{{What: HadConsequence, Taken: made}}
}

// Failure returns the signal that a consequence of the incident could not be carried out. The rules
// for it only tell people, so nothing can fail again because of it.
func (i Incident) Failure(taken Taken, now time.Time) signals.Signal {
	about := i.Subject
	about.Reference = string(i.ID)
	return signals.Signal{
		ID: wire.NewID(), Source: signals.Own, Kind: signals.ConsequenceFailed, Time: wire.At(now),
		Subject: about, Codes: []string{string(taken.Consequence), taken.Code}, Evidence: []wire.EvidenceRef{},
	}
}

// union returns the first texts and those of the others that are new.
func union(first, others []string) []string {
	made := slices.Clone(first)
	for _, each := range others {
		if !slices.Contains(made, each) {
			made = append(made, each)
		}
	}
	return made
}
