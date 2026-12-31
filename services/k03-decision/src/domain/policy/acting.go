// Who the rules see beside the principal when somebody acts for it: the agent, the delegation and somebody
// outside who talks to the agent (K03 LLD 2 and 4).

package policy

import "github.com/cedar-policy/cedar-go"

// ServiceAccount is the principal of an organisational agent (ADR-0025).
type ServiceAccount struct {
	ID    string
	State string
	Areas []string
	Owner string
	// Deputy is empty when there is none at the moment.
	Deputy string
	// Users is the group of those who may use and instruct the agent.
	Users string
	// External says that the agent talks to people outside (ADR-0027).
	External bool
}

// Entity returns the service account as the rules see it.
func (s ServiceAccount) Entity() cedar.Entity {
	values := cedar.RecordMap{
		"areas": areaEntities(s.Areas), "state": cedar.String(s.State), "owner": Entity("Person", s.Owner),
		"users": Entity("Group", s.Users), "external": cedar.Boolean(s.External),
	}
	if s.Deputy != "" {
		values["deputy"] = Entity("Person", s.Deputy)
	}
	return cedar.Entity{UID: Entity("ServiceAccount", s.ID), Attributes: cedar.NewRecord(values)}
}

// Agent is what the rules know about the agent that acts: from K02 and K04, never from the caller.
type Agent struct {
	ID        string
	Area      string
	State     string
	Ceiling   string
	RiskClass string
	// Person is the one for whom a personal instance acts; empty for every other agent.
	Person string
}

// Entity returns the agent as the rules see it.
func (a Agent) Entity() cedar.Entity {
	values := cedar.RecordMap{
		"area": Entity("Area", a.Area), "state": cedar.String(a.State),
		"autonomy_ceiling": cedar.String(a.Ceiling), "risk_class": cedar.String(a.RiskClass),
	}
	if a.Person != "" {
		values["person"] = Entity("Person", a.Person)
	}
	return cedar.Entity{UID: Entity("Agent", a.ID), Attributes: cedar.NewRecord(values)}
}

// ExternalParty is somebody outside who talks to the agent of a service account.
type ExternalParty struct {
	ID      string
	Level   string
	Channel string
	// Reference and Domain are empty when nobody has proved them.
	Reference string
	Domain    string
}

// Entity returns the external party as the rules see it.
func (e ExternalParty) Entity() cedar.Entity {
	values := cedar.RecordMap{"level": cedar.String(e.Level), "channel": cedar.String(e.Channel)}
	if e.Reference != "" {
		values["reference"] = cedar.String(e.Reference)
	}
	if e.Domain != "" {
		values["domain"] = cedar.String(e.Domain)
	}
	return cedar.Entity{UID: Entity("ExternalParty", e.ID), Attributes: cedar.NewRecord(values)}
}

// Delegation is what the rules know about the delegation under which an agent acts.
type Delegation struct {
	ID       string
	Mode     string
	Autonomy string
}

// record returns the delegation as a part of the context.
func (d Delegation) record() cedar.Record {
	return cedar.NewRecord(cedar.RecordMap{
		"id": cedar.String(d.ID), "mode": cedar.String(d.Mode), "autonomy": cedar.String(d.Autonomy),
	})
}
