package signals

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp41"

func TestSignalsComeTogetherByWhatTheyAreAbout(t *testing.T) {
	for name, one := range map[string]struct {
		kind    Kind
		subject Subject
		group   string
	}{
		"the agent, whatever it did": {
			GuardianBlock, Subject{Agent: agent, ActionType: "mail.send", Reference: "x"},
			"guardian_block agent " + string(agent),
		},
		"the action type when no agent is named": {
			GuardianBlock, Subject{ActionType: "mail.send"}, "guardian_block action_type mail.send",
		},
		"the tool of an execution, not the agent": {
			ExecutionUnknown, Subject{Agent: agent, Tool: "crm", Reference: "x"}, "execution_unknown tool crm",
		},
		"an execution of which only the ID is known": {
			ExecutionUnknown, Subject{Reference: "0190"}, "execution_unknown  0190",
		},
		"a part that signals of the kind never name": {
			ToolFailure, Subject{Agent: agent, Reference: "x"}, "tool_failure  x",
		},
		"the platform": {EvidenceInconsistent, Subject{}, "evidence_inconsistent  "},
	} {
		if group := (Signal{Kind: one.kind, Subject: one.subject}).Group(); group != one.group {
			t.Errorf("%s: %q", name, group)
		}
	}
}

func TestAnIncidentSaysOnlyWhatAllItsSignalsSay(t *testing.T) {
	first := Subject{Agent: agent, Tool: "crm", ActionType: "record.change", Reference: "one", Area: "works"}
	other := Subject{Agent: agent, Tool: "mail", ActionType: "record.change", Reference: "two"}
	if common := first.Common(other); common != (Subject{Agent: agent, ActionType: "record.change", Area: "works"}) {
		t.Errorf("in common %+v", common)
	}
	if common := first.Common(first); common != first {
		t.Errorf("the same twice is %+v", common)
	}
	if common := first.Common(Subject{}); common != (Subject{Area: "works"}) {
		t.Errorf("with nothing %+v", common)
	}
}
