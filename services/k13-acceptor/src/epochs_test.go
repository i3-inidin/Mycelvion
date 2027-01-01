// The whole unit after a restore that has lost entries (K13 LLD 6.1): the administrator permits a new epoch, two
// people confirm it, and what is left of the one before stays readable.

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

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

// permit is the administrator who permits an epoch. The unit has to start afterwards.
func (a *acceptor) permit(epoch uint64) {
	maps.Copy(a.settings, map[string]string{
		"NEW_EPOCH": strconv.FormatUint(epoch, 10), "NEW_EPOCH_REASON": "backup_restore",
		"NEW_EPOCH_UNTIL": time.Now().Add(time.Hour).Format(time.RFC3339),
	})
}

// confirm is K14, which says that two people have released a halt of the installation.
func (a *acceptor) confirm() {
	a.t.Helper()
	now := wire.Now()
	_, err := a.writer("k14", nil).Write(servicetest.Run(a.t), evidence.Entry{
		Type: "k14.release", Key: "release", Fields: map[string]any{
			"halt": wire.NewID(), "change": "observation", "second_person": true, "at": now,
			"observation_until": wire.At(now.Add(time.Hour)),
		},
	})
	if err != nil {
		a.t.Fatal(err)
	}
}

// renew loses an entry that nobody has but a checkpoint, and brings the unit, which has ended, into the second
// epoch. It has ended again afterwards.
func (a *acceptor) renew() {
	a.t.Helper()
	size := uint64(len(a.entries()))
	a.signed.Sign(chain.Signed{Epoch: 1, Size: size + 1, Root: wire.SHA256([]byte("a tree with one entry more"))})
	a.permit(2)
	a.run()
	until(a.t, "k13.halted.epoch", a.attempt("early"))
	a.confirm()
	a.end()
}

// reads checks what K05 can read when its first three entries are left and three more are lost.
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
	expected := map[string]any{
		"epoch": 2.0, "reason": "backup_restore", "lost_from": 3.0, "lost_to": 5.0,
		"last_witnessed_checkpoint": 3.0, "last_witnessed_root": string(left.Root),
		"restored_size": 3.0, "restored_root": string(left.Root),
	}
	place := client.Input{Path: map[string]string{"sequence": "0"}}
	if _, err := own.Call(ctx, "getEntry", place, &beginning); err != nil || beginning.Epoch != 2 ||
		beginning.Type != chain.Beginning || !maps.Equal(beginning.Fields, expected) {
		a.t.Errorf("the first entry of the second epoch: %+v, %v", beginning, err)
	}
	a.began(ctx)
	included, leaf := a.proof("/v1/proofs/inclusion?epoch=1&sequence=1&size=3"), raw(a.t, written[1].Hash)
	err := proof.VerifyInclusion(rfc6962.DefaultHasher, 1, 3, leaf, included, raw(a.t, left.Root))
	if err != nil {
		a.t.Error(err)
	}
}

// began checks that K17 learns when the first entry of the first epoch was accepted, whichever epoch it is now.
func (a *acceptor) began(ctx context.Context) {
	a.t.Helper()
	var first, said struct {
		Time wire.Timestamp `json:"time"`
	}
	place := client.Input{Path: map[string]string{"sequence": "0"}, Query: url.Values{"epoch": {"1"}}}
	_, read := a.client("k05", nil).Call(ctx, "getEntry", place, &first)
	_, asked := a.client("k17", nil).Call(ctx, "getBeginning", client.Input{}, &said)
	if err := errors.Join(read, asked); err != nil || said.Time.IsZero() || said.Time.String() != first.Time.String() {
		a.t.Errorf("the chain began at %s instead of %s, %v", said.Time, first.Time, err)
	}
}

// The volume comes back from a backup, while the database is still that of before. Three of six entries are lost.
func TestTheUnitGoesOnInANewEpoch(t *testing.T) {
	unit, ctx := start(t), servicetest.Run(t)
	first, left := unit.three(ctx, "first"), unit.sign()
	unit.signed.Stamp()
	unit.end()
	copied := unit.backup()
	unit.run()
	unit.Address()
	second := unit.three(ctx, "second")
	unit.sign()
	unit.end()

	unit.settings["LOG_DIR"] = copied
	unit.run()
	until(t, "k13.halted.consistency", unit.attempt("late"))
	unit.healthIs(state{Acceptor: "halted", Log: "degraded"})
	unit.end()

	unit.permit(2)
	unit.run()
	until(t, "k13.halted.epoch", unit.attempt("late"))
	unit.healthIs(state{"halted", "ready", 2, 1})
	unit.reads(ctx, left, first)
	unit.confirm()
	places, err := unit.writer("k05", nil).WriteAll(ctx, []evidence.Entry{
		question("first-a", "web"), question("second-a", "web"),
	})
	if err != nil || places[0] != first[0] || places[1].Sequence != 2 || places[1].Hash == second[0].Hash {
		t.Errorf("repeated at %v, %v; before the restore at %v and %v", places, err, first[0], second[0])
	}
	unit.healthIs(state{"ready", "ready", 2, 3})
	unit.end()
	chained(t, unit.entries(), 3)

	maps.Copy(unit.settings, storetest.Settings(t, unit.kernel.Installation)) // now the database is new
	unit.run()
	unit.Address()
	unit.reads(ctx, left, first)
	if said := unit.attempt("later")(); said != "written" {
		t.Errorf("%s, although two people have confirmed the epoch before the restart", said)
	}
}

// The right to write entries of K13 is no right to say how an epoch begins.
func TestNobodyBeginsAnEpochOverTheContract(t *testing.T) {
	unit := start(t)
	for _, caller := range []string{workload, "k13-checkpoint", "k14"} {
		_, err := unit.client(caller, nil).Call(servicetest.Run(t), "writeEntry", client.Input{
			Header: http.Header{"Idempotency-Key": {"a"}},
			Body: map[string]any{"type": chain.Beginning, "version": 3, "fields": map[string]any{
				"epoch": 2, "lost_from": 0, "lost_to": 0, "restored_size": 0, "reason": "storage_loss",
			}},
		}, nil)
		if codeOf(err) != "k13.forbidden.denied" {
			t.Errorf("%s: %v", caller, err)
		}
	}
}
