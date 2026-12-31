// Tests of the way back from an entry to its decision.

package journal

import (
	"context"
	"encoding/json/v2"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/review"
)

// entries are what the evidence chain finds in every run.
type entries []evidence.Stored

func (e entries) OfRun(
	_ context.Context, _ wire.ID, _ string, _ uint64, take func(entry evidence.Stored) error,
) error {
	for _, entry := range e {
		if err := take(entry); err != nil {
			return err
		}
	}
	return nil
}

// recorded returns the entry of a decision about one document as the chain has it.
func recorded(t *testing.T, made decision.Decision) evidence.Stored {
	t.Helper()
	written := &chain{}
	made.Question = decision.Question{Action: "read", Resources: []decision.Resource{{Type: "Document", ID: "doc-1"}}}
	if _, err := (Journal{written}).Record(t.Context(), made); err != nil {
		t.Fatal(err)
	}
	fields, err := json.Marshal(written.entry.Fields)
	if err != nil {
		t.Fatal(err)
	}
	return evidence.Stored{
		Sequence: 7, Leaf: wire.SHA256(fields), Time: wire.Now(), Area: "sales",
		Principal: "p-01h2xcejqtf2nbrexx3vqjhp41", Fields: fields,
	}
}

func TestADecisionComesBackFromItsEntry(t *testing.T) {
	findings := []decision.Finding{
		{Allowed: true, Rules: []string{"default.one", "default.two"}},
		{Step: decision.StepPolicies, Reason: decision.RuleForbids, Rules: []string{"baseline.one"}},
		{Step: decision.StepPrincipal, Reason: decision.PrincipalInactive},
	}
	var stored entries
	var expected []review.Past
	for _, finding := range findings {
		made := decision.Decision{ID: wire.NewID(), PolicyVersion: "1.1.0", Findings: []decision.Finding{finding}}
		entry := recorded(t, made)
		stored = append(stored, entry)
		expected = append(expected, review.Past{
			Finding: finding, ID: made.ID, Time: entry.Time, Area: entry.Area, Principal: entry.Principal,
			Action: "read", Resource: "Document/doc-1", PolicyVersion: "1.1.0", Evidence: entry.Reference(),
		})
	}
	for limit := 1; limit <= len(findings); limit++ {
		var found []review.Past
		err := Past{stored}.OfRun(t.Context(), wire.NewID(), 0, func(past review.Past) bool {
			found = append(found, past)
			return len(found) < limit
		})
		if err != nil || !reflect.DeepEqual(found, expected[:limit]) {
			t.Errorf("up to %d: %+v, %v", limit, found, err)
		}
	}
}

// Leaving out an entry would hide a decision from the reviewers.
func TestAnEntryThatCannotBeReadIsAnError(t *testing.T) {
	const id = `"decision_id":"0190a5d2-7c1e-7a3b-8f00-000000000001"`
	for name, fields := range map[string]string{
		"without its ID":            `{"decision":"allowed"}`,
		"a denial without its step": `{` + id + `,"decision":"denied"}`,
		"a step without its denial": `{` + id + `,"decision":"allowed","step":3}`,
		"no object":                 `[]`,
	} {
		err := Past{entries{{Sequence: 5, Fields: []byte(fields)}}}.OfRun(
			t.Context(), wire.NewID(), 0, func(review.Past) bool { return true })
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestABatchDeniedAtOnceSaysWhy(t *testing.T) {
	written := &chain{}
	made := decision.Decision{
		ID: wire.NewID(), PolicyVersion: "1.1.0", Findings: []decision.Finding{
			{Step: decision.StepPrincipal, Reason: decision.PrincipalInactive},
			{Step: decision.StepPrincipal, Reason: decision.PrincipalInactive},
		},
		Question: decision.Question{Action: "read", Batch: true, Resources: []decision.Resource{
			{Type: "Document", ID: "doc-1"}, {Type: "Document", ID: "doc-2"},
		}},
	}
	if _, err := (Journal{written}).Record(t.Context(), made); err != nil {
		t.Fatal(err)
	}
	fields := written.entry.Fields.(batch)
	if fields.ID != made.ID || fields.Step != decision.StepPrincipal || fields.Reason != decision.PrincipalInactive {
		t.Errorf("entry %+v", fields)
	}
	text, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	kind, _ := evidence.Types.EvidenceType("k03.decision.batch")
	if err := kind.CheckFields(text); err != nil {
		t.Errorf("K13 refuses the entry: %v", err)
	}
}
