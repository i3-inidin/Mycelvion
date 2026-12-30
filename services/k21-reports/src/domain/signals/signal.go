// Signals: what a component or a person noticed, and in which incident it comes together with others.

package signals

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Subject says what a signal or an incident is about. It never names a person (I-12).
type Subject struct {
	Agent      wire.Pseudonym `json:"agent,omitzero"`
	Tool       string         `json:"tool,omitzero"`
	ActionType string         `json:"action_type,omitzero"`
	// Reference names what else it is about, e.g. an execution or a plan.
	Reference string    `json:"reference,omitzero"`
	Area      wire.Area `json:"area,omitzero"`
}

// Get returns the value of a part, or nothing if it is not named.
func (s Subject) Get(part Part) string {
	switch part {
	case Agent:
		return string(s.Agent)
	case Tool:
		return s.Tool
	case ActionType:
		return s.ActionType
	}
	return ""
}

// Common returns the subject without everything that another one names differently: an incident says
// only what is true for all its signals. The area belongs to the agent or tool and stays.
func (s Subject) Common(other Subject) Subject {
	if s.Agent != other.Agent {
		s.Agent = ""
	}
	if s.Tool != other.Tool {
		s.Tool = ""
	}
	if s.ActionType != other.ActionType {
		s.ActionType = ""
	}
	if s.Reference != other.Reference {
		s.Reference = ""
	}
	return s
}

// Signal is one thing that was noticed.
type Signal struct {
	// ID is that of the event or of the report, so that one that comes twice counts once.
	ID     wire.ID        `json:"id"`
	Source string         `json:"source"`
	Kind   Kind           `json:"kind"`
	Time   wire.Timestamp `json:"time"`
	Subject
	// Run leads to the traces and to the entries of the evidence chain.
	Run wire.ID `json:"run,omitzero"`
	// Codes are the reason or the rules that the source named.
	Codes []string `json:"codes,omitzero"`
	// Description is what a person wrote who reported it.
	Description string             `json:"description,omitzero"`
	Evidence    []wire.EvidenceRef `json:"evidence"`
	// Reporter is that person. Nothing that leaves the unit has it.
	Reporter wire.Pseudonym `json:"-"`
	// Due is the day until when somebody has to act, if the source has said one.
	Due wire.Timestamp `json:"-"`
}

// About returns the part of a subject that signals of a kind are about, with its value. Without one it
// is the reference, and without that the platform.
func (k Kind) About(subject Subject) (Part, string) {
	for _, part := range origins[k].parts {
		if value := subject.Get(part); value != "" {
			return part, value
		}
	}
	return "", subject.Reference
}

// Group names the signals that belong together: the same kind about the same agent, tool, action type
// or reference.
func (s Signal) Group() string {
	part, value := s.Kind.About(s.Subject)
	return string(s.Kind) + " " + string(part) + " " + value
}
