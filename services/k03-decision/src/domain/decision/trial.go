// One question on its way through the steps.

package decision

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// trial holds what is known about a question so far. A finding is final as soon as it is set.
type trial struct {
	call     callctx.Call
	question Question
	rules    *policy.Combination
	findings []Finding

	resources     []cedar.Entity
	circumstances policy.Circumstances
	// contexts has the circumstances per data class, because only the class differs between items.
	contexts map[string]cedar.Record
	// entities are the principal, the purpose and the people the rules have looked for.
	entities cedar.EntityMap
	// people are the principals K02 was asked about; nil for one it does not know.
	people map[wire.Pseudonym]*facts.Principal
	// asked is when the oldest facts were asked for.
	asked time.Time
}

// newTrial starts with everything the call and the question say.
func newTrial(call callctx.Call, question Question, rules *policy.Combination) *trial {
	count := len(question.Resources)
	return &trial{
		call: call, question: question, rules: rules,
		findings: make([]Finding, count), resources: make([]cedar.Entity, count),
		contexts: map[string]cedar.Record{}, entities: cedar.EntityMap{},
		people: map[wire.Pseudonym]*facts.Principal{},
	}
}

// open returns the places of the resources without a finding.
func (t *trial) open() []int {
	var places []int
	for index, finding := range t.findings {
		if !finding.Allowed && finding.Step == 0 {
			places = append(places, index)
		}
	}
	return places
}

// judged returns the places of the resources on which the rules have decided.
func (t *trial) judged() []int {
	var places []int
	for index, finding := range t.findings {
		if finding.Allowed || finding.Step == StepPolicies {
			places = append(places, index)
		}
	}
	return places
}

// deny ends the question for every resource that has no finding yet.
func (t *trial) deny(step Step, reason Reason) {
	for _, index := range t.open() {
		t.findings[index] = Finding{Step: step, Reason: reason}
	}
}

// setPurpose fixes the circumstances that are the same for every resource.
func (t *trial) setPurpose(purpose catalogue.Purpose) {
	entity := policy.Purpose{
		ID: purpose.ID, DataClasses: purpose.DataClasses, Paths: purpose.Paths, AgentsAllowed: purpose.AgentsAllowed,
	}.Entity()
	t.entities[entity.UID] = entity
	t.circumstances = policy.Circumstances{
		Area: string(t.call.Token.Area), Purpose: purpose.ID, Path: purpose.Path(t.call.Caller), Autonomy: byPerson,
		Channel: t.question.Channel, ActionType: t.question.ActionType, AmountCents: t.question.AmountCents,
		SecondPerson: t.question.SecondPerson, Session: t.question.Session,
	}
}

// learn asks for the facts about principals and keeps them for the rest of the question.
func (t *trial) learn(ctx context.Context, source Facts, ids ...wire.Pseudonym) error {
	answer, err := source.About(ctx, ids...)
	if err != nil {
		return err
	}
	for _, id := range ids {
		found := answer.Principals[id]
		t.people[id] = found
		if found != nil {
			entity := entityOf(found, t.call.Token.Area)
			t.entities[entity.UID] = entity
		}
	}
	if t.asked.IsZero() || answer.Asked.Before(t.asked) {
		t.asked = answer.Asked
	}
	return nil
}

// class returns the data class that counts for one resource: its own when the question has none.
func (t *trial) class(index int) string {
	if t.question.DataClass != "" {
		return t.question.DataClass
	}
	class, _ := t.question.Resources[index].Attributes["data_class"].(string)
	return class
}

// context returns the circumstances for one resource.
func (t *trial) context(index int) cedar.Record {
	class := t.class(index)
	found, known := t.contexts[class]
	if !known {
		circumstances := t.circumstances
		circumstances.DataClass = class
		found = circumstances.Context()
		t.contexts[class] = found
	}
	return found
}

// item has the entities for one resource: the shared ones, and the resource as the caller described it.
type item struct {
	resource cedar.Entity
	shared   cedar.EntityMap
}

// Get implements cedar.EntityGetter.
func (i item) Get(uid cedar.EntityUID) (cedar.Entity, bool) {
	if uid == i.resource.UID {
		return i.resource, true
	}
	found, known := i.shared[uid]
	return found, known
}

// evaluate asks the rules about one resource.
func (t *trial) evaluate(index int) policy.Result {
	subject := t.call.Token.Subject
	request := cedar.Request{
		Principal: policy.Entity(kindOf(subject), string(subject)), Action: policy.Action(t.question.Action),
		Resource: t.resources[index].UID, Context: t.context(index),
	}
	return t.rules.Evaluate(request, item{t.resources[index], t.entities})
}

// decision returns the answer without its evidence.
func (t *trial) decision() Decision {
	decision := Decision{
		ID: wire.NewID(), Question: t.question, Findings: t.findings, PolicyVersion: t.rules.Version,
		Delegation: t.call.Token.Delegation,
	}
	if !t.question.Batch && t.findings[0].Allowed && isReading(t.question.Action) {
		decision.ReusableUntil = t.asked.Add(facts.MaxAge)
		if expires := time.Unix(t.call.Token.Expires, 0); expires.Before(decision.ReusableUntil) {
			decision.ReusableUntil = expires
		}
	}
	return decision
}

// isReading reports whether an allow may be used again for a few seconds (K03 LLD 7).
func isReading(action string) bool {
	return action == "read" || action == "personal.read"
}

// kindOf returns the type of a principal in the entity model.
func kindOf(subject wire.Pseudonym) string {
	switch {
	case subject.IsPerson():
		return "Person"
	case subject.IsServiceAccount():
		return "ServiceAccount"
	case subject.IsAgent():
		return "Agent"
	}
	return "Service"
}

// entityOf returns a principal as the rules see it in a question about an area. The rules know a role by
// the name of a group, so a person is a member of those whose role they have there.
func entityOf(principal *facts.Principal, area wire.Area) cedar.Entity {
	id := string(principal.ID)
	if principal.ID.IsPerson() {
		groups := slices.Clone(principal.Groups)
		for _, role := range principal.Roles {
			if role.Area == area {
				groups = append(groups, role.Name)
			}
		}
		return policy.Person{
			ID: id, State: principal.State, Areas: principal.Areas, Groups: groups,
			Manager: string(principal.Manager),
		}.Entity()
	}
	return policy.Service{ID: id, Component: strings.TrimPrefix(id, "s-"), Areas: principal.Areas}.Entity()
}

// agrees reports whether the ID of a resource says the same as its attributes, for the types whose
// ID repeats one (K03 LLD 4.1). The evidence names only the ID.
func (r Resource) agrees() bool {
	text := func(name string) string {
		value, _ := r.Attributes[name].(string)
		return value
	}
	kind, name, _ := strings.Cut(r.ID, "/")
	switch r.Type {
	case "AuditScope", "CostScope", "PrivacyScope", "RuleSet":
		return r.ID == text("area")
	case "Feature":
		return strings.HasSuffix(r.ID, "@"+text("area"))
	case "HaltScope":
		return kind == text("scope") && (kind != "area" || name == text("area"))
	case "KnowledgeScope":
		return kind != "area" || name == text("area")
	case "ModelCatalogue":
		// The ID "installation" goes with no area.
		return name == text("area")
	case "PersonalStore":
		return r.ID == text("owner")
	case "Secret":
		return strings.HasPrefix(r.ID, text("owner")+"/")
	}
	return true
}

// news returns the people nobody has asked K02 about yet.
func (t *trial) news(missing []string) []wire.Pseudonym {
	var found []wire.Pseudonym
	for _, name := range missing {
		// A rule can name somebody who cannot exist; there is nothing to learn about them.
		id, err := wire.ParsePseudonym(name)
		if err != nil {
			continue
		}
		if _, asked := t.people[id]; !asked && !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	return found
}
