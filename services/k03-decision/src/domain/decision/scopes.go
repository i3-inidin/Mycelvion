// What the scopes of a delegation and the steps of a plan cover (K03 LLD 3.2).

package decision

import (
	"context"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

const (
	read         = "read"
	personalRead = "personal.read"
	disclose     = "disclose"
	agentRequest = "agent.request"
	modelUse     = "model.use"

	// asking is the kind of a step in which the agent asks the assistant (K02 LLD part 2, 4.1), and
	// writing the kind that names an action type and its target.
	asking, writing = "ask", "write"
)

// stepActions are the actions that belong to each kind of step but writing.
var stepActions = map[string][]string{
	"read":       {read, personalRead},
	"deliver":    {read},
	"model_call": {modelUse},
	asking:       {read, personalRead, modelUse},
	"disclose":   {disclose, agentRequest},
}

// checkScopes denies what the delegation does not cover, and what the token does not: its scope says what
// of the delegation this step needs.
func (e *Engine) checkScopes(ctx context.Context, t *trial) error {
	if t.isAssisted() {
		return nil
	}
	mode := e.Schema.Mode(t.question.Action)
	for _, scopes := range [][]string{t.acting.Delegation.Scopes, strings.Fields(t.call.Token.Scope)} {
		covers := e.covers(mode, scopes)
		if err := t.learnOwners(ctx, e.Facts, covers); err != nil {
			return err
		}
		for _, index := range t.open() {
			if !t.isCovered(index, covers) {
				t.findings[index] = Finding{Step: StepDelegation, Reason: ScopeNotCovered}
			}
		}
	}
	return nil
}

// isAssisted reports whether the assistant asks for a model while it answers an agent. Then the assistant
// has chosen the model, so neither the scopes nor the admission of the agent are about it.
func (t *trial) isAssisted() bool {
	step := t.acting.Step
	return t.question.Action == modelUse && step != nil && step.Kind == asking
}

// covers returns what scopes with a mode cover. A scope that fits no pattern covers nothing.
func (e *Engine) covers(mode string, scopes []string) []catalogue.Cover {
	var found []catalogue.Cover
	for _, scope := range scopes {
		given, text, _ := strings.Cut(scope, ":")
		if given != mode {
			continue
		}
		if cover, known := e.Catalogues.Cover(text); known {
			found = append(found, cover)
		}
	}
	return found
}

// learnOwners asks about the owners of the resources if a scope covers those of the principal's team.
func (t *trial) learnOwners(ctx context.Context, source Facts, covers []catalogue.Cover) error {
	if !slices.ContainsFunc(covers, func(each catalogue.Cover) bool { return each.Owner == catalogue.Team }) {
		return nil
	}
	var owners []string
	for _, index := range t.open() {
		owners = append(owners, t.question.Resources[index].text("owner"))
	}
	return t.learn(ctx, source, t.news(owners)...)
}

// isCovered reports whether one of the covers has a resource of the question.
func (t *trial) isCovered(index int, covers []catalogue.Cover) bool {
	resource := t.question.Resources[index]
	if t.question.Action == agentRequest {
		// The scopes are about what the request tells the other agent. K01 compares them with its content.
		return len(covers) > 0
	}
	space := resource.text("space")
	if resource.Type == "KnowledgeSpace" {
		space = resource.ID
	}
	return slices.ContainsFunc(covers, func(each catalogue.Cover) bool {
		return slices.Contains(each.Entities, resource.Type) &&
			(each.Kind == "" || each.Kind == resource.text("kind")) &&
			(each.Space == "" || each.Space == space) &&
			t.isOwned(resource.text("owner"), each.Owner)
	})
}

// isOwned reports whether an owner is one of those a scope names.
func (t *trial) isOwned(owner, wanted string) bool {
	subject := t.call.Token.Subject
	switch wanted {
	case "":
		return true
	case catalogue.Self:
		return owner == string(subject)
	case catalogue.Team:
		found := t.people[wire.Pseudonym(owner)]
		return found != nil && found.Manager == subject
	}
	// About the requester: K03 does not know whom an item is about. K01 withholds all others (ADR-0023).
	return t.question.Action == disclose
}

// checkStep denies what the step of the signed plan is not about. The targets of reading and of models
// are not compared here: the component that consumes the token of the step has done that.
func (t *trial) checkStep() {
	step := t.acting.Step
	if step == nil || !step.Open {
		t.deny(StepDelegation, StepMissing)
		return
	}
	for _, index := range t.open() {
		if !t.fits(step, t.question.Resources[index].ID) {
			t.findings[index] = Finding{Step: StepDelegation, Reason: StepMismatch}
		}
	}
}

// fits reports whether a step is about the action of the question on a resource.
func (t *trial) fits(step *facts.Step, id string) bool {
	if step.Kind != writing {
		return slices.Contains(stepActions[step.Kind], t.question.Action)
	}
	return step.Action == t.question.actionType() && step.Target == id
}
