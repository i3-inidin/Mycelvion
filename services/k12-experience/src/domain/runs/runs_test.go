package runs_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

var everyOrigin = []runs.Origin{
	runs.AgentAction, runs.ToolResponse, runs.UserFeedback, runs.Reconciliation, runs.ContentRead,
}

// Nobody can send what a person says, and nobody can send what another component has seen.
func TestEverySenderHasItsOrigins(t *testing.T) {
	for sender, allowed := range map[string][]runs.Origin{
		"k05": {runs.AgentAction, runs.ContentRead},
		"k06": {runs.AgentAction, runs.ContentRead},
		"k09": {runs.ToolResponse, runs.ContentRead},
		"k10": {runs.ToolResponse},
		"k11": {runs.ToolResponse, runs.Reconciliation},
		"k01": nil,
	} {
		for _, origin := range everyOrigin {
			record := runs.Record{Parts: []runs.Part{{Origin: origin, Kind: "step"}}}
			if err := record.Check(sender); errors.Is(err, runs.ErrOrigin) == slices.Contains(allowed, origin) {
				t.Errorf("%s sends %s: %v", sender, origin, err)
			}
		}
	}
}

func TestWhatARecordSays(t *testing.T) {
	first, second := wire.ID("0198c1a2-0000-7000-8000-000000000001"), wire.ID("0198c1a2-0000-7000-8000-000000000002")
	record := runs.Record{
		ToolVersions: map[string]string{"crm.contact.update": "1.4.0"},
		Parts: []runs.Part{
			{Origin: runs.ContentRead, Kind: "passage", Object: second, Source: "graph"},
			{Origin: runs.ContentRead, Kind: "passage", Object: first, Source: "statement"},
			{Origin: runs.ContentRead, Kind: "passage", Object: second, Source: "graph"},
			{Origin: runs.AgentAction, Kind: "draft"},
			{Origin: runs.AgentAction, Kind: "outcome", Code: "abstained.no_evidence"},
		},
	}
	if record.Signals() != 2 || record.Ending() != "abstained.no_evidence" {
		t.Errorf("%d signals, ended with %q", record.Signals(), record.Ending())
	}
	if objects := record.Objects(); !slices.Equal(objects, []wire.ID{first, second}) {
		t.Errorf("objects %v", objects)
	}
	if sources := record.Sources(); !slices.Equal(sources, []string{"graph", "statement"}) {
		t.Errorf("sources %v", sources)
	}
	if tool, one := record.Tool(); !one || tool != "crm.contact.update/1.4.0" {
		t.Errorf("tool %q", tool)
	}
	record.ToolVersions["crm.contact.read"] = "2.0.0"
	if tool, one := record.Tool(); one {
		t.Errorf("one of several tools: %q", tool)
	}
	if empty := (runs.Record{}); empty.Ending() != "" || len(empty.Objects()) != 0 || empty.Signals() != 0 {
		t.Error("an empty record says something")
	}
}
