package signals

import (
	"slices"
	"strings"
	"testing"
)

func TestWhatNobodyCanUseIsLeftOutAndSaidSo(t *testing.T) {
	signal := Signal{
		Subject: Subject{
			Agent: "k05-assistant", Tool: "mail to anna", ActionType: strings.Repeat("a", 65), Reference: "a@b.example",
		},
		Codes: []string{"rule-1@3", "two words", "other"},
	}
	readable := signal.Readable()
	if readable.Subject != (Subject{}) {
		t.Errorf("kept %+v", readable.Subject)
	}
	want := []string{
		"unreadable.agent", "unreadable.tool", "unreadable.action_type", "unreadable.reference", "unreadable.code",
		"rule-1@3", "other",
	}
	if !slices.Equal(readable.Codes, want) {
		t.Errorf("codes %q", readable.Codes)
	}
}

func TestAReadableSignalStaysAsItIs(t *testing.T) {
	signal := Signal{
		Subject: Subject{Agent: agent, Tool: "crm", ActionType: "record.change", Reference: "guardian/mail:1"},
		Codes:   []string{"content.unknown_recipient"},
	}
	readable := signal.Readable()
	if readable.Subject != signal.Subject || !slices.Equal(readable.Codes, signal.Codes) {
		t.Errorf("changed to %+v", readable)
	}
	signal.Codes = slices.Repeat([]string{"one"}, 60)
	if kept := len(signal.Readable().Codes); kept != 50 {
		t.Errorf("%d codes", kept)
	}
}
