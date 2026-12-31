// One question on its way through the steps.

package decision

import (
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
	// entities are the principal, the purpose, who acts, and the people the rules have looked for.
	entities cedar.EntityMap
	// people are the principals K02 was asked about; nil for one it does not know.
	people map[wire.Pseudonym]*facts.Principal
	// acting is what K02 says about the agent that acts; zero without one.
	acting facts.Acting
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
	t.show(policy.Purpose{
		ID: purpose.ID, DataClasses: purpose.DataClasses, Paths: purpose.Paths, AgentsAllowed: purpose.AgentsAllowed,
	}.Entity())
	t.circumstances = policy.Circumstances{
		Area: string(t.call.Token.Area), Purpose: purpose.ID, Path: purpose.Path(t.call.Caller), Autonomy: byPerson,
		Channel: t.question.Channel, ActionType: t.question.ActionType, AmountCents: t.question.AmountCents,
		SecondPerson: t.question.SecondPerson, Session: t.question.Session,
	}
	if actor := t.call.Token.Actor; actor != nil && !actor.Subject.IsAgent() {
		t.circumstances.Intermediary = string(actor.Subject)
	}
}

// class returns the data class that counts for one resource: its own when the question has none.
func (t *trial) class(index int) string {
	if t.question.DataClass != "" {
		return t.question.DataClass
	}
	return t.question.Resources[index].text("data_class")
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
	return action == read || action == personalRead
}

// agrees reports whether the ID of a resource says the same as its attributes, for the types whose
// ID repeats one (K03 LLD 4.1). The evidence names only the ID.
func (r Resource) agrees() bool {
	kind, name, _ := strings.Cut(r.ID, "/")
	switch r.Type {
	case "AuditScope", "CostScope", "IdentityScope", "PrivacyScope", "RuleSet":
		return r.ID == r.text("area")
	case "Feature":
		return strings.HasSuffix(r.ID, "@"+r.text("area"))
	case "HaltScope":
		return kind == r.text("scope") && (kind != "area" || name == r.text("area"))
	case "KnowledgeScope":
		return kind != "area" || name == r.text("area")
	case "ModelCatalogue":
		// The ID "installation" goes with no area.
		return name == r.text("area")
	case "PersonalStore":
		return r.ID == r.text("owner")
	case "Secret":
		return strings.HasPrefix(r.ID, r.text("owner")+"/")
	}
	return true
}
