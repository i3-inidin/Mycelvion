// What the rules see besides the resource: the principal, other people, the purpose and the
// circumstances of a question (K03 LLD 2 and 4).

package policy

import "github.com/cedar-policy/cedar-go"

// Person is what the rules know about a person: from K02, never from the caller.
type Person struct {
	ID     string
	State  string
	Areas  []string
	Groups []string
	// Manager is empty when the IDM names none.
	Manager string
}

// Entity returns the person as a member of their groups.
func (p Person) Entity() cedar.Entity {
	values := cedar.RecordMap{"areas": areaEntities(p.Areas), "state": cedar.String(p.State)}
	if p.Manager != "" {
		values["manager"] = Entity("Person", p.Manager)
	}
	groups := make([]cedar.EntityUID, len(p.Groups))
	for index, group := range p.Groups {
		groups[index] = Entity("Group", group)
	}
	return cedar.Entity{
		UID: Entity("Person", p.ID), Parents: cedar.NewEntityUIDSet(groups...), Attributes: cedar.NewRecord(values),
	}
}

// Service is a component of the platform as a principal.
type Service struct {
	ID        string
	Component string
	Areas     []string
}

// Entity returns the service as the rules see it.
func (s Service) Entity() cedar.Entity {
	return cedar.Entity{UID: Entity("Service", s.ID), Attributes: cedar.NewRecord(cedar.RecordMap{
		"component": cedar.String(s.Component), "areas": areaEntities(s.Areas),
	})}
}

// Purpose is an entry of the purpose catalogue.
type Purpose struct {
	ID            string
	DataClasses   []string
	Paths         []string
	AgentsAllowed bool
}

// Entity returns the purpose as the rules see it.
func (p Purpose) Entity() cedar.Entity {
	return cedar.Entity{UID: Entity("Purpose", p.ID), Attributes: cedar.NewRecord(cedar.RecordMap{
		"data_classes": textSet(p.DataClasses), "paths": textSet(p.Paths),
		"agents_allowed": cedar.Boolean(p.AgentsAllowed),
	})}
}

// Session is what an agent session has touched so far (I-07).
type Session struct {
	UntrustedInput bool
	SensitiveData  bool
	ExternalEffect bool
}

// Circumstances are the context of a question. What is empty or nil is unknown, and the rules see
// that it is missing.
type Circumstances struct {
	Area    string
	Purpose string
	Path    string
	// Autonomy is "person" without an agent.
	Autonomy     string
	Channel      string
	DataClass    string
	ActionType   string
	AmountCents  *int64
	SecondPerson *bool
	Session      *Session
	// Agent acts for the principal under Delegation, and Intermediary is a component between them and the
	// call. InstructedBy is the person who told the agent of a service account what to do, and Requester
	// the external party that talks to it.
	Agent        string
	Delegation   *Delegation
	Intermediary string
	InstructedBy string
	Requester    string
}

// Context returns the circumstances as the rules see them.
func (c Circumstances) Context() cedar.Record {
	values := cedar.RecordMap{
		"area": Entity("Area", c.Area), "purpose": Entity("Purpose", c.Purpose),
		"path": cedar.String(c.Path), "autonomy": cedar.String(c.Autonomy),
	}
	for name, text := range map[cedar.String]string{
		"channel": c.Channel, "data_class": c.DataClass, "action_type": c.ActionType, "intermediary": c.Intermediary,
	} {
		if text != "" {
			values[name] = cedar.String(text)
		}
	}
	for name, who := range map[cedar.String][2]string{
		"agent": {"Agent", c.Agent}, "instructed_by": {"Person", c.InstructedBy},
		"requester": {"ExternalParty", c.Requester},
	} {
		if who[1] != "" {
			values[name] = Entity(who[0], who[1])
		}
	}
	if c.Delegation != nil {
		values["delegation"] = c.Delegation.record()
	}
	if c.AmountCents != nil {
		values["amount_cents"] = cedar.Long(*c.AmountCents)
	}
	if c.SecondPerson != nil {
		values["second_person"] = cedar.Boolean(*c.SecondPerson)
	}
	if c.Session != nil {
		values["session"] = cedar.NewRecord(cedar.RecordMap{
			"untrusted_input": cedar.Boolean(c.Session.UntrustedInput),
			"sensitive_data":  cedar.Boolean(c.Session.SensitiveData),
			"external_effect": cedar.Boolean(c.Session.ExternalEffect),
		})
	}
	return cedar.NewRecord(values)
}

// areaEntities returns areas as a set of entities.
func areaEntities(areas []string) cedar.Set {
	members := make([]cedar.Value, len(areas))
	for index, area := range areas {
		members[index] = Entity("Area", area)
	}
	return cedar.NewSet(members...)
}

// textSet returns texts as a set.
func textSet(texts []string) cedar.Set {
	members := make([]cedar.Value, len(texts))
	for index, text := range texts {
		members[index] = cedar.String(text)
	}
	return cedar.NewSet(members...)
}
