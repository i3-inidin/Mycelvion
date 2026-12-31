// Tests of the end of a request and its proof package (K17 LLD 3.4).

package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ended is the event about the end of a request.
func (r dataRequest) ended() string {
	return fmt.Sprintf(`k17.request.completed {"kind":%q,"request":%q,"subject":%q}`, r.Kind, r.ID, r.Subject)
}

// An erasure is complete when the evidence chain has a checkpoint over all that was done. The person and the
// data protection officer get the package, and nobody else learns of it.
func TestAnErasureEndsWithItsProof(t *testing.T) {
	s := start(t)
	s.keyed()
	made := s.allErase()
	s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	if _, code := s.fetches(mia, made.ID); code != "conflict.state" {
		t.Errorf("the package of a request that has not ended: %q", code)
	}
	s.sign()
	found := s.ends(mia, made.ID)
	wanted := slices.Concat([]string{"k17.request opened"},
		slices.Repeat([]string{"k17.request confirmed"}, 1+len(others)), []string{"k17.erasure"})
	if !slices.Equal(found.entries, wanted) || len(found.withheld) != 0 {
		t.Errorf("proven are %q, and %q in part", found.entries, found.withheld)
	}
	var certificates []struct {
		ID wire.ID `json:"id"`
	}
	if err := json.Unmarshal(found.files["certificates.json"], &certificates); err != nil || len(certificates) != 3 {
		t.Errorf("certificates %s, %v", found.files["certificates.json"], err)
	}
	about := string(found.files["request.json"])
	if !strings.Contains(about, `"component": "k19"`) || !strings.Contains(about, `"after_restore": "A backup`) {
		t.Errorf("the package does not say who is not asked, or what a restore does: %s", about)
	}
	last := s.Chain.Entries("k17.request")[len(wanted)-1]
	if text := string(last.Fields); !strings.Contains(text, `"completed"`) ||
		!strings.Contains(text, string(found.manifest)) {
		t.Errorf("the last entry about the request is %s", text)
	}
	if left := s.sees(mia, made.ID); left.Note != "" {
		t.Errorf("the note is still there: %q", left.Note)
	}
	s.expect(made.asked(1, "k02"), made.asked(1, others...), made.ended())
	s.silent()
}

// The person and the data protection officer of the area get the same package, and nobody else learns that
// there is one. A request that was refused has none.
func TestWhoGetsAProofPackage(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "objection")
	s.done(made.ID, 1, "nothing_held", append([]string{"k02"}, others...)...)
	s.sign()
	s.ends(mia, made.ID)
	own, _ := s.fetches(mia, made.ID)
	if again, code := s.fetches(dora, made.ID); code != "" || !bytes.Equal(again, own) {
		t.Errorf("the officer gets another package: %q", code)
	}
	for _, stranger := range []wire.Pseudonym{mats, olga} {
		if _, code := s.fetches(stranger, made.ID); code != "invalid.not_found" {
			t.Errorf("somebody else asks for the package: %q", code)
		}
	}
	refused := s.opens(mats, "objection")
	reject := verdict(refused.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		t.Fatalf("reject: %q", code)
	}
	if _, code := s.fetches(mats, refused.ID); code != "conflict.state" {
		t.Errorf("the package of a request that was refused: %q", code)
	}
}

// The package waits for a checkpoint over the last entry. After an hour people are told.
func TestAProofPackageWaitsForItsCheckpoint(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "objection")
	s.done(made.ID, 1, "nothing_held", append([]string{"k02"}, others[1:]...)...)
	s.sign()
	s.done(made.ID, 1, "nothing_held", "k01")
	s.rounds()
	if found := s.sees(mia, made.ID); found.State != "closing" {
		t.Errorf("before there is a checkpoint over the last entry: %s", found.State)
	}
	s.notice("requests of people", false)
	s.pass(time.Hour)
	s.notice("requests of people: without a proof package for an hour: 1", true)
	s.notary.change(func(n *notary) { n.failure = "halted.provider" })
	s.notice("without a proof package for an hour: 1; they wait", true)
	s.notary.change(func(n *notary) { n.failure = "" })
	s.sign()
	if found := s.ends(mia, made.ID); len(found.entries) != stated || found.files["certificates.json"] != nil {
		t.Errorf("proven are %q", found.entries)
	}
	s.notice("requests of people", false)
}

// K17 hands nothing on that does not hold: another tree than that of the note, or the proof of another
// place.
func TestAProofThatDoesNotHoldEndsNothing(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "objection")
	s.done(made.ID, 1, "nothing_held", append([]string{"k02"}, others...)...)
	tree := checkpointtest.Grow(t, s.Chain.Leaves()...)
	s.Chain.Prove(func(uint64, uint64) ([]wire.Hash, error) { return []wire.Hash{wire.SHA256(nil)}, nil })
	s.publish(1, tree)
	s.notice("requests of people: they wait", true)
	s.notary.change(func(n *notary) {
		n.latest = maps.Clone(n.latest)
		n.latest["root"] = wire.SHA256(nil)
	})
	s.Chain.Prove(tree.Inclusion)
	s.rounds()
	if found := s.sees(mia, made.ID); found.State != "closing" {
		t.Errorf("with a root that is not that of the note: %s", found.State)
	}
	s.publish(1, tree)
	s.ends(mia, made.ID)
	s.silent()
}

// What only K13 may see stays out of the package of a request that somebody has opened for another one. The
// package says so.
func TestAnOpeningForSomebodyElseIsProvenInPart(t *testing.T) {
	s := start(t)
	var made dataRequest
	body := map[string]any{"kind": "rectification", "subject": mia, "note": words}
	if code := s.call(dora, "openRequest", sends(nil, body), &made); code != "" {
		t.Fatalf("open: %q", code)
	}
	s.done(made.ID, 1, "nothing_held", append([]string{"k02"}, others...)...)
	s.sign()
	if found := s.ends(dora, made.ID); !slices.Equal(found.withheld, []string{"k17.request opened"}) {
		t.Errorf("proven in part are %q of %q", found.withheld, found.entries)
	}
}

// After a restore the tree of K13 begins anew. What stands in the one before is named without a proof.
func TestAfterARestoreOfK13(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "objection")
	s.done(made.ID, 1, "nothing_held", append([]string{"k02"}, others...)...)
	s.publish(2, checkpointtest.Grow(t, wire.SHA256([]byte("restored"))))
	found := s.ends(mia, made.ID)
	var said struct {
		Evidence     []wire.EvidenceRef `json:"evidence"`
		WithoutProof []wire.EvidenceRef `json:"without_proof"`
	}
	if err := json.Unmarshal(found.files["request.json"], &said); err != nil {
		t.Fatal(err)
	}
	if len(said.Evidence) != stated || !slices.Equal(said.WithoutProof, said.Evidence) || len(found.entries) != 0 {
		t.Errorf("without a proof are %v of %v; proven are %q", said.WithoutProof, said.Evidence, found.entries)
	}
}
