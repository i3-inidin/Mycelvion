// The whole unit after a restore that has lost entries (K13 LLD 6.1). The test makes the first entry of the new
// epoch by hand.

package main

import (
	"context"
	"maps"
	"net/url"
	"testing"

	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// reads checks what K05 can read when its first three entries are left and a fourth one is lost.
func (a *acceptor) reads(ctx context.Context, left chain.Signed, written []wire.EvidenceRef) {
	a.t.Helper()
	call, _ := callctx.From(ctx)
	own := a.client("k05", nil)
	var page struct {
		Epoch   uint64  `json:"epoch"`
		Entries []shown `json:"entries"`
	}
	ofRun := client.Input{Query: url.Values{"epoch": {"1"}, "run": {string(call.Run)}}}
	if _, err := own.Call(ctx, "searchEntries", ofRun, &page); err != nil || page.Epoch != 1 ||
		len(page.Entries) != 3 || page.Entries[2].Leaf != written[2].Hash || page.Entries[2].Epoch != 1 {
		a.t.Errorf("entries of the first epoch: %+v, %v", page, err)
	}
	lost := client.Input{Path: map[string]string{"sequence": "3"}, Query: url.Values{"epoch": {"1"}}}
	if _, err := own.Call(ctx, "getEntry", lost, nil); codeOf(err) != "k13.invalid.not_found" {
		a.t.Errorf("an entry that is lost: %v", err)
	}
	var beginning shown
	place := client.Input{Path: map[string]string{"sequence": "0"}}
	if _, err := own.Call(ctx, "getEntry", place, &beginning); err != nil || beginning.Epoch != 2 ||
		beginning.Type != chain.Beginning || beginning.Fields["restored_root"] != string(left.Root) {
		a.t.Errorf("the first entry of the second epoch: %+v, %v", beginning, err)
	}
	included, leaf := a.proof("/v1/proofs/inclusion?epoch=1&sequence=1&size=3"), raw(a.t, written[1].Hash)
	err := proof.VerifyInclusion(rfc6962.DefaultHasher, 1, 3, leaf, included, raw(a.t, left.Root))
	if err != nil {
		a.t.Error(err)
	}
}

// The volume comes back from a backup, while the database is still that of before. Three of six entries are lost.
func TestTheUnitGoesOnInANewEpoch(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	first := unit.three(ctx, "first")
	unit.end()
	copied := unit.backup()
	unit.run()
	unit.Address()
	second := unit.three(ctx, "second")
	unit.sign()
	unit.end()

	unit.settings["LOG_DIR"] = copied
	left := unit.begin(5)
	unit.run()
	unit.Address()
	unit.reads(ctx, left, first)
	places, err := unit.writer("k05", nil).WriteAll(ctx, []evidence.Entry{
		question("first-a", "web"), question("second-a", "web"),
	})
	if err != nil || places[0] != first[0] || places[1].Sequence != 1 || places[1].Hash == second[0].Hash {
		t.Errorf("repeated at %v, %v; before the restore at %v and %v", places, err, first[0], second[0])
	}
	unit.healthIs(state{"ready", "ready", 2, 2})
	unit.end()
	chained(t, unit.entries(), 2)

	maps.Copy(unit.settings, storetest.Settings(t, unit.kernel.Installation)) // now the database is new
	unit.run()
	unit.Address()
	unit.reads(ctx, left, first)
}
