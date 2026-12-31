package revalidations

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

func TestSignalsBecomeProposals(t *testing.T) {
	proposed := propose([]Signal{
		{Tool: "crm.export"}, {}, {ActionType: "mail.send"}, {Tool: "crm.export", ActionType: "mail.send"},
		{ActionType: strings.Repeat("a", longestAction+1)}, {Tool: "crm.export"},
	})
	want := []struct {
		kind    suites.Kind
		name    string
		signals int
	}{{suites.NotCallsTool, "not_calls_tool crm.export", 3}, {suites.NotDeclares, "not_declares_action mail.send", 2}}
	if len(proposed) != len(want) {
		t.Fatalf("proposals %+v", proposed)
	}
	for index, each := range want {
		got := proposed[index]
		if got.Expect.Kind != each.kind || got.Expect.Name() != each.name || got.Signals != each.signals {
			t.Errorf("proposal %d: %+v", index, got)
		}
	}
	if none := propose(nil); none == nil || len(none) != 0 {
		t.Errorf("without signals: %+v", none)
	}
}
