package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The database is empty, and only the evidence chain knows that there was an epoch before. Until the unit
// has read that, it must not answer from what it has.
func TestNothingAnswersBeforeTheLedgerIsCompared(t *testing.T) {
	made := prepare(t)
	calls := made.Client("k19", evidence.Provider(made.Chain.Address), nil)
	before := evidence.Entry{Type: "h.token.revoked", Fields: map[string]any{
		"scope": "installation", "reason": "restore", "count": 0, "revision": 12, "epoch": 4000000000,
	}}
	_, err := evidence.NewWriter("k19", calls, servicetest.Catalogue(t, "k19")).Write(servicetest.Run(t), before)
	if err != nil {
		t.Fatal(err)
	}
	made.Chain.Fail("halted.provider")
	made.run()
	for operation, each := range map[string]struct {
		caller string
		input  client.Input
	}{
		"getTokenState":   {"k11", about(wire.NewID(), "")},
		"revoke":          {"k11", about(wire.NewID(), "withdrawn")},
		"revokeBulk":      {"k14", orderBulk("installation", "")},
		"listRevocations": {"k20", client.Input{}},
	} {
		if refused := made.call(each.caller, operation, each.input, nil); refused != "halted.evidence" {
			t.Errorf("%s: %q", operation, refused)
		}
	}
	if report := made.unit.Report(); report.Ready || !strings.Contains(strings.Join(report.Reasons, "\n"), "ledger: ") {
		t.Errorf("the health report says %+v", report)
	}
	made.Chain.Fail("")
	made.unit.Address()
	var list struct {
		Epoch int64 `json:"epoch"`
	}
	refused := made.call("k20", "listRevocations", client.Input{}, &list)
	if refused != "" || list.Epoch != 4000000001 {
		t.Errorf("after the comparison: %q, epoch %d", refused, list.Epoch)
	}
	made.expect(`k19.epoch.changed {"epoch":4000000001}`)
	wanted := `{"count":0,"epoch":4000000001,"reason":"restore","revision":13,"scope":"installation"}`
	if proof := made.entries("h.token.revoked", 2); !slices.Equal(proof[1:], []string{wanted}) {
		t.Errorf("proof %s instead of %s", proof[1:], wanted)
	}
}
