// Tests of the keys of a person that K18 destroys at the end of an erasure (K17 LLD 3.4).

package main

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ringsOfMia are the keys that Mia has in the tests, in the order in which a request shows them. The
// evidence chain has only one of its three classes.
var ringsOfMia = []keys.Ring{
	{Purpose: "k02.order", Holder: mia},
	{Purpose: "k12.user", Holder: mia},
	{Purpose: "k13.person", Holder: mia, Year: 2026, Retention: "standard"},
}

// keyed lets K02, K12 and K13 make the keys of Mia that are not there: K13 by itself, the others for her.
func (s *stage) keyed() {
	s.t.Helper()
	call := callctx.NewCall("audit")
	call.Token = &callctx.Token{Subject: mia}
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	for _, ring := range ringsOfMia {
		component, _, _ := strings.Cut(ring.Purpose, ".")
		calls := s.Client(component, keys.Provider(s.Vault.Address), s.Issuer.Session(*call.Token))
		if err := keys.NewService(calls, servicetest.Catalogue(s.t, component)).CreateRing(ctx, ring); err != nil {
			s.t.Fatal(err)
		}
	}
}

// allErase returns an erasure of Mia that every holder has confirmed.
func (s *stage) allErase() dataRequest {
	s.t.Helper()
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "done", "k02")
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", others...)
	return made
}

// shows waits until a request shows how far each key of Mia is, e.g. "k12.user executed".
func (s *stage) shows(id wire.ID, wanted ...string) (found dataRequest) {
	s.t.Helper()
	s.wait(fmt.Sprintf("keys %q", wanted), func() bool {
		found = s.sees(mia, id)
		var shown []string
		for _, each := range found.Keys {
			shown = append(shown, strings.Join(strings.Fields(each.Purpose+" "+each.Retention+" "+each.State), " "))
		}
		return slices.Equal(shown, wanted)
	})
	return found
}

// certified returns the certificates that the evidence chain has for the only erasure.
func (s *stage) certified(id wire.ID) []wire.ID {
	s.t.Helper()
	entry := s.Chain.Only(s.t, "k17.erasure")
	var fields struct {
		Request      wire.ID   `json:"request"`
		Certificates []wire.ID `json:"destruction_certificates"`
	}
	if err := json.Unmarshal(entry.Fields, &fields); err != nil || fields.Request != id || len(entry.Persons) != 0 {
		s.t.Errorf("the entry of the erasure: %+v, %v", entry, err)
	}
	return fields.Certificates
}

// When every holder has erased, K18 destroys the keys that the person has, and K13 gets the certificates.
func TestTheKeysGoAfterTheLastHolder(t *testing.T) {
	s := start(t)
	s.keyed()
	made := s.opens(mia, "erasure")
	s.shows(made.ID, "k02.order waiting", "k12.user waiting", "k13.person long waiting",
		"k13.person short waiting", "k13.person standard waiting")
	s.done(made.ID, 1, "done", "k02")
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", others[1:]...)
	if s.Vault.Used("destroy") != 0 {
		t.Error("K17 destroys keys although K01 has not confirmed")
	}
	s.done(made.ID, 1, "nothing_held", "k01")
	found := s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	wanted := []wire.ID{found.Keys[0].Certificate, found.Keys[1].Certificate, found.Keys[4].Certificate}
	if certificates := s.certified(made.ID); !slices.Equal(certificates, wanted) || found.State != "closing" {
		t.Errorf("%s with the certificates %q instead of %q", found.State, certificates, wanted)
	}
	for _, each := range found.Keys {
		if gone := each.State == "executed"; gone == each.Executed.IsZero() || gone == each.BackupFreeFrom.IsZero() {
			t.Errorf("the times of a key: %+v", each)
		}
	}
	s.silent()
}

// Keys can be gone before the erasure: a ring at the end of its retention or for an order that K18 has lost,
// or the key of a ring alone, because others may know it. All of them are proven, and none counts as one
// that never was.
func TestKeysThatWentBeforeTheErasureAreProven(t *testing.T) {
	s := start(t)
	s.keyed()
	if !s.Vault.Compromise(ringsOfMia[1]) {
		t.Fatal("K12 has no key")
	}
	k13 := keys.NewService(s.Client("k13", keys.Provider(s.Vault.Address), nil), servicetest.Catalogue(t, "k13"))
	before, err := k13.DestroyRing(servicetest.Run(t), ringsOfMia[2], keys.Destruction{
		Reason: "retention_end", Request: wire.NewID(), Checked: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	made := s.allErase()
	found := s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	wanted := []wire.ID{found.Keys[0].Certificate, found.Keys[1].Certificate, before.ID}
	if certificates := s.certified(made.ID); !slices.Equal(certificates, wanted) || slices.Contains(wanted, "") {
		t.Errorf("the certificates %q instead of %q", certificates, wanted)
	}
}

// K18 can be slow or away. The request waits for it, K17 tells people after 14 days, and nothing is proven
// before the last key is gone.
func TestAnErasureWaitsForK18(t *testing.T) {
	s := start(t)
	s.keyed()
	s.Vault.Delay(true)
	made := s.allErase()
	s.shows(made.ID, "k02.order requested", "k12.user requested", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard requested")
	s.pass(14 * day)
	s.notice("requests of people: delayed: 1, waiting for k18", true)
	s.expect(made.asked(1, "k02"), made.asked(1, others...), fmt.Sprintf(
		`k17.request.delayed {"due":%q,"kind":"erasure","missing":["k18"],"request":%q}`, made.Due, made.ID))
	s.Vault.Fail("halted.provider")
	s.notice("requests of people: delayed: 1, waiting for k18; they wait", true)
	if found := s.Chain.Entries("k17.erasure"); len(found) != 0 {
		t.Errorf("proven although keys are there: %+v", found)
	}
	s.Vault.Fail("")
	s.Vault.Delay(false)
	s.notice("requests of people", false)
	if found := s.certified(made.ID); len(found) != 3 {
		t.Errorf("certificates %q", found)
	}
}

// K18 can have destroyed every key while its entries do not reach K13. Nothing counts as erased then, however long it
// takes, and people read for what the request waits.
func TestAnErasureWaitsForTheEntriesOfK18(t *testing.T) {
	const unrecorded = "with keys that k18 has destroyed without an entry in k13 for an hour: 1"
	s := start(t)
	s.keyed()
	s.Vault.Unrecord(true)
	made := s.allErase()
	wanted := []string{"k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed"}
	found := s.shows(made.ID, wanted...)
	if found.State != "closing" || found.Keys[0].Evidence.Hash != "" {
		t.Errorf("without the entries: %s, %+v", found.State, found.Keys[0])
	}
	s.pass(time.Hour)
	s.notice("requests of people: "+unrecorded, true)
	s.pass(14 * day)
	s.notice("requests of people: delayed: 1, waiting for k18; "+unrecorded, true)
	if entries := s.Chain.Entries("k17.erasure"); len(entries) != 0 {
		t.Errorf("proven although the keys can come back: %+v", entries)
	}
	s.Vault.Unrecord(false)
	s.notice("requests of people", false)
	found = s.shows(made.ID, wanted...)
	if certificates := s.certified(made.ID); len(certificates) != 3 || found.Keys[0].Evidence.Hash == "" {
		t.Errorf("certificates %q, %+v", certificates, found.Keys[0])
	}
}

// K18 can have lost a ring and its destruction before the evidence chain has it. The certificate that it has given is
// no proof then, and that there never was such a key is not true: nothing counts as erased, and people read both.
func TestAnErasureDoesNotEndWhenK18DeniesAKey(t *testing.T) {
	const denied = "with keys of which k18 has given a certificate and says now that there were none: 1"
	s := start(t)
	s.keyed()
	s.Vault.Unrecord(true)
	made := s.allErase()
	before := s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	s.Vault.Forget(ringsOfMia[1])
	s.notice("requests of people: "+denied, true)
	s.Vault.Unrecord(false)
	s.wait("the entries about the other keys", func() bool {
		found := s.sees(mia, made.ID)
		return found.Keys[0].Evidence.Hash != "" && found.Keys[4].Evidence.Hash != ""
	})
	found := s.shows(made.ID, "k02.order executed", "k12.user contradicted", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	if found.State != "closing" || found.Keys[1].Certificate != before.Keys[1].Certificate {
		t.Errorf("%s, %+v instead of %+v", found.State, found.Keys[1], before.Keys[1])
	}
	s.pass(14 * day)
	s.notice("requests of people: delayed: 1, waiting for k18; "+denied, true)
	if entries := s.Chain.Entries("k17.erasure"); len(entries) != 0 {
		t.Errorf("proven although K18 contradicts itself: %+v", entries)
	}
}

// What a legal hold of K17 keeps goes when the hold ends. If only K18 sees a hold, K17 asks it again after
// an hour.
func TestALegalHoldKeepsKeys(t *testing.T) {
	s := start(t)
	s.keyed()
	s.Vault.Hold(ringsOfMia[2], true)
	hold := s.propose(mia)
	s.decided(lars, hold.ID, "confirm", "active")
	made := s.allErase()
	found := s.shows(made.ID, "k02.order executed", "k12.user refused_legal_hold", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard refused_legal_hold")
	if found.State != "kept_by_legal_hold" {
		t.Errorf("under the holds: %s", found.State)
	}
	s.decided(lena, hold.ID, "propose_release", "release_proposed")
	s.decided(lars, hold.ID, "confirm_release", "released")
	s.Vault.Hold(ringsOfMia[2], false)
	s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard refused_legal_hold")
	s.pass(time.Hour)
	found = s.shows(made.ID, "k02.order executed", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	if certificates := s.certified(made.ID); found.State != "closing" || len(certificates) != 3 {
		t.Errorf("after the holds: %s with the certificates %q", found.State, certificates)
	}
}

// K17 names the keys of the evidence chain only for the years since it began, and for all when nobody knows that.
func TestOnlyYearsOfTheEvidenceChainHaveKeys(t *testing.T) {
	s := start(t)
	s.pass(365 * 24 * time.Hour)
	classes := []string{"k13.person long waiting", "k13.person short waiting", "k13.person standard waiting"}
	named := func(years int) []string {
		found := []string{"k02.order waiting", "k12.user waiting"}
		return append(found, slices.Repeat(classes, years)...)
	}
	s.shows(s.opens(mia, "erasure").ID, named(2)...)
	s.Chain.Begin(s.now())
	made := s.opens(mats, "erasure")
	if found := s.sees(mats, made.ID).Keys; len(found) != len(named(1)) {
		t.Errorf("when the chain has begun this year: %+v", found)
	}
	s.Chain.Begin(s.now().Add(365 * 24 * time.Hour))
	made = s.opens(lena, "erasure")
	if found := s.sees(lena, made.ID).Keys; len(found) != len(named(2)) {
		t.Errorf("when the chain says that it begins next year: %+v", found)
	}
	warned := func(line string) bool { return strings.Contains(line, "began at a time that is still to come") }
	if !slices.ContainsFunc(s.unit.Log.Messages(), warned) {
		t.Error("nobody hears that a clock is wrong")
	}
}

// If K02 can erase the person only later, keys that came since the first destruction go too.
func TestNewKeysGoAfterTheErasureInK02(t *testing.T) {
	s := start(t)
	s.keyed()
	made := s.opens(mia, "erasure")
	s.done(made.ID, 1, "refused_legal_hold", "k02")
	s.expect(made.asked(1, "k02"), made.asked(1, others...))
	s.done(made.ID, 1, "done", others...)
	s.shows(made.ID, "k02.order refused_legal_hold", "k12.user executed", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person standard executed")
	s.keyed()
	s.pass(time.Hour)
	s.reaches(mia, made.ID, "k02", "waiting")
	s.done(made.ID, 2, "done", "k02")
	s.pass(time.Hour)
	s.expect(made.asked(1, "k02"), made.asked(1, others...), made.asked(2, "k02"), made.asked(2, others...))
	s.done(made.ID, 2, "done", others...)
	s.shows(made.ID, "k02.order executed", "k12.user executed", "k12.user executed",
		"k13.person long nothing_held", "k13.person long nothing_held",
		"k13.person short nothing_held", "k13.person short nothing_held",
		"k13.person standard executed", "k13.person standard executed")
	if found := s.certified(made.ID); len(found) != 5 {
		t.Errorf("certificates %q", found)
	}
}
