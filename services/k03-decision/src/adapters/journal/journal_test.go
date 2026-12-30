// Tests of the names in the evidence; the stage tests of the unit check whole entries.

package journal

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

// chain keeps the last entry.
type chain struct {
	entry evidence.Entry
}

func (c *chain) Write(_ context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	c.entry = entry
	return wire.EvidenceRef{}, nil
}

func TestEveryResourceHasANameInTheEvidence(t *testing.T) {
	long := strings.Repeat("x", 256)
	kind, _ := evidence.Types.EvidenceType("f.access")
	for id, expected := range map[string]string{
		"doc-1":                       "Document/doc-1",
		"people.absence-read@sales":   "Document/people.absence-read%40sales",
		"50%":                         "Document/50%25",
		"Straße 1":                    "Document/Stra%C3%9Fe%201",
		"doc@sha256:0123":             "Document/doc%40sha256:0123",
		"https://files.test/a?b=c#d~": "Document/https://files.test/a%3Fb=c#d~",
		long:                          "Document@" + string(wire.SHA256([]byte(long))),
	} {
		written := &chain{}
		made := decision.Decision{
			ID: wire.NewID(), PolicyVersion: "1.1.0", Findings: []decision.Finding{{Allowed: true}},
			Question: decision.Question{Action: "read", Resources: []decision.Resource{{Type: "Document", ID: id}}},
		}
		if _, err := (Journal{written}).Record(t.Context(), made); err != nil {
			t.Fatal(err)
		}
		if name := written.entry.Fields.(access).Resource; name != expected {
			t.Errorf("%.40s is %s, expected %s", id, name, expected)
		}
		if named := written.entry.Fields.(access).ID; named != made.ID || written.entry.Key != string(made.ID) {
			t.Errorf("the entry of %s names %s and has the key %q", made.ID, named, written.entry.Key)
		}
		text, err := json.Marshal(written.entry.Fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := kind.CheckFields(text); err != nil {
			t.Errorf("K13 refuses the name of %.40s: %v", id, err)
		}
	}
}
