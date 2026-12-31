// Step 5: K04 has admitted who asks and what is used (K03 LLD 3.1).

package decision

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// checkAdmission is step 5: K04 has admitted the agent, as it runs and for what it wants, and a model for
// content of the data class. Both hold in the area of the question.
func (e *Engine) checkAdmission(ctx context.Context, t *trial) error {
	var wanted []facts.Registered
	entry, agent := t.entry(), t.acting.Agent
	if agent != nil {
		if agent.Entry == "" {
			t.deny(StepAdmission, AgentNotAdmitted)
			return nil
		}
		wanted = append(wanted, entry)
	}
	if t.question.Action == modelUse {
		for _, index := range t.open() {
			wanted = append(wanted, t.model(index))
		}
	}
	admissions, err := e.Admissions.Of(ctx, wanted...)
	if err != nil {
		return err
	}
	if agent != nil {
		e.checkAgent(t, admissions[entry])
	}
	if t.question.Action != modelUse {
		return nil
	}
	for _, index := range t.open() {
		if !admissions[t.model(index)].Covers(t.class(index)) {
			t.findings[index] = Finding{Step: StepAdmission, Reason: ModelNotAdmitted}
		}
	}
	return nil
}

// entry returns how K04 knows the agent that acts.
func (t *trial) entry() facts.Registered {
	named := facts.Registered{Kind: "agent", Area: t.call.Token.Area}
	if t.acting.Agent != nil {
		named.Subject = t.acting.Agent.Entry
	}
	return named
}

// model returns how K04 knows the model a question is about.
func (t *trial) model(index int) facts.Registered {
	return facts.Registered{Kind: "model", Subject: t.question.Resources[index].ID, Area: t.call.Token.Area}
}

// checkAgent denies what the admission of the agent does not cover, and shows the agent to the rules.
func (e *Engine) checkAgent(t *trial, admission facts.Admission) {
	agent := t.acting.Agent
	if !admission.Admitted || admission.Manifest != agent.Runtime.Manifest {
		// Another version of the agent, or none at all, has passed the review.
		t.deny(StepAdmission, AgentNotAdmitted)
		return
	}
	for _, index := range t.open() {
		if !e.isWithin(t, admission, index) {
			t.findings[index] = Finding{Step: StepAdmission, Reason: AgentNotAdmitted}
		}
	}
	if admission.Ceiling != "" {
		t.circumstances.Autonomy = lowest(t.circumstances.Autonomy, admission.Ceiling)
	}
	t.show(policy.Agent{
		ID: string(agent.ID), Area: agent.Areas[0], State: agent.State, Ceiling: agent.Ceiling,
		RiskClass: admission.RiskClass, Person: string(agent.Runtime.Person),
	}.Entity())
}

// isWithin reports whether the question about one resource is within the limits of an agent's admission. K11
// compares its tools, and K01 the agents it may ask.
func (e *Engine) isWithin(t *trial, admission facts.Admission, index int) bool {
	if class := t.class(index); class != "" && !slices.Contains(admission.DataClasses, class) {
		return false
	}
	switch action := t.question.Action; {
	case action == modelUse:
		return t.isAssisted() || slices.Contains(admission.Models, t.question.Resources[index].ID)
	case e.Schema.IsTyped(action):
		return slices.Contains(admission.ActionTypes, t.question.actionType())
	}
	return true
}
