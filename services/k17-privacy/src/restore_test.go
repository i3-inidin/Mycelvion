// Tests of what K17 does when its own database came back from a backup (K17 LLD 3.6).

package main

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// tables has everything that a backup of the tests brings back. The comparison comes first, as in the unit, so that
// nobody waits for the other.
var tables = []string{
	"chain_comparison", "data_request", "data_request_part", "data_request_decision", "data_request_key",
	"data_request_proof", "legal_hold", "legal_hold_person", "legal_hold_step", "loss",
}

const (
	// comparisons is the beginning of every notice about the evidence chain.
	comparisons = "comparisons with the evidence chain: "
	lacks       = "the database lacks what the evidence chain has"
	counted     = "the database lacks what counts as dealt with by the configuration"
)

// backup copies the database and returns what puts the copy back.
func (s *stage) backup() (putBack func()) {
	s.t.Helper()
	run := func(statements []string) error {
		return s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
			for _, each := range statements {
				if _, err := tx.Exec(s.t.Context(), each); err != nil {
					return err
				}
			}
			return nil
		})
	}
	var copies []string
	back := []string{"TRUNCATE " + strings.Join(tables, ", ")}
	for _, each := range tables {
		copies = append(copies, fmt.Sprintf("CREATE TABLE saved_%s AS TABLE %s", each, each))
		back = append(back, fmt.Sprintf("INSERT INTO %s TABLE saved_%s", each, each))
	}
	if err := run(copies); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		s.t.Helper()
		s.wait("the backup is back", func() bool { return run(back) == nil })
	}
}

// later moves the clock and waits until K17 has compared its database at the new time.
func (s *stage) later(by time.Duration) {
	s.t.Helper()
	s.pass(by)
	s.wait("a comparison at the new time", func() bool {
		return s.count("SELECT count(*) FROM chain_comparison WHERE until >= $1", s.now()) == 1
	})
}

// again starts the unit once more, after something has happened to its database.
func (s *stage) again(meanwhile func()) {
	s.t.Helper()
	if err := s.unit.Stop(); err != nil {
		s.t.Fatal(err)
	}
	meanwhile()
	s.runs()
}

// handled lets the administrator name the time at which K17 has found the last loss, and starts the unit with it.
func (s *stage) handled() {
	s.t.Helper()
	var last time.Time
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), "SELECT max(found) FROM loss").Scan(&last)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	s.again(func() { s.settings["LOSSES_HANDLED_UNTIL"] = wire.At(last).String() })
	s.compared()
}

// What the controller has refused since the backup was made is refused again before anybody can act on it, and K17
// asks no other holder. The evidence chain may have lost entries as well: what an earlier epoch says still counts.
func TestARefusalCountsAgainAfterARestore(t *testing.T) {
	s := start(t)
	begin := s.now()
	made := s.opens(mia, "erasure")
	s.expect(made.asked(1, "k02"))
	s.done(made.ID, 1, "done", "k02")
	putBack := s.backup()
	reject := verdict(made.ID, map[string]any{"decision": "reject"})
	if code := s.call(dora, "decideRequest", reject, nil); code != "" {
		t.Fatalf("Dora refuses it: %q", code)
	}
	refused := fmt.Sprintf(`k17.request.rejected {"kind":"erasure","request":%q,"subject":%q}`, made.ID, mia)
	s.expect(made.asked(1, "k02"), refused)
	s.again(func() {
		putBack()
		s.pass(time.Hour) // The others would be due now.
		s.Chain.Lose(len(s.Chain.Entries("")))
		s.Chain.Fail("halted.provider")
	})
	for operation, input := range map[string]client.Input{
		"checkRequest": at(made.ID), "listErasures": sinceThen(begin), "checkLegalHolds": about(mia),
	} {
		if code := s.ask("k02", operation, input, nil); code != "halted.comparison" {
			t.Errorf("%s before the comparison: %q", operation, code)
		}
	}
	s.notice(comparisons+"they wait", true)
	s.Chain.Fail("")
	s.compared()
	var said struct {
		Wanted bool `json:"wanted"`
	}
	if code := s.ask("k02", "checkRequest", at(made.ID), &said); said.Wanted || code != "" {
		t.Errorf("after the comparison K02 learns %t, %q", said.Wanted, code)
	}
	if found := s.confirmedBy("k02", begin); len(found) != 0 {
		t.Errorf("K02 has to erase %q again", found)
	}
	found := s.sees(mia, made.ID)
	if found.State != "rejected" || len(found.Decisions) != 1 || found.Decisions[0].Decision != "reject" ||
		found.Decisions[0].Justification != "" || s.round(made.ID, "k12") != 0 {
		t.Errorf("after the comparison: %+v", found)
	}
	if entries := s.Chain.Entries("k17.request"); len(entries) != 0 {
		t.Errorf("the refusal is proven a second time: %+v", entries)
	}
	s.expect(made.asked(1, "k02"), refused, refused)
	s.notice(comparisons, false)
	s.silent()
}

// What was opened since the backup is lost, and K17 says how much. Nobody learns that no legal hold keeps the data of
// a person until people have dealt with it and the administrator has said so.
func TestWhatIsMissingAfterARestore(t *testing.T) {
	s := start(t)
	begin := s.now()
	putBack := s.backup()
	s.later(time.Hour)
	erasure := s.opens(mia, "erasure")
	s.opens(mats, "access")
	kept := s.propose(mats).ID
	s.decided(lars, kept, "confirm", "active")
	s.propose(mia)
	s.Chain.Fail("halted.provider")
	putBack()
	if code := s.ask("k02", "checkRequest", at(erasure.ID), nil); code != "halted.comparison" {
		t.Errorf("a database that was put back while the unit runs: %q", code)
	}
	s.Chain.Fail("")
	s.notice(comparisons+lacks+": erasures: 1, legal holds: 1, proposed legal holds: 1, other requests: 1, "+
		"the last found at 20", true)
	if found := s.unit.Log.Attribute(t, lacks, "id"); found != string(erasure.ID) {
		t.Errorf("the log names %q first", found)
	}
	for _, person := range []wire.Pseudonym{mats, lena} {
		if code := s.ask("k18", "checkLegalHolds", about(person), nil); code != "halted.comparison" {
			t.Errorf("K18 asks for holds of %s: %q", person, code)
		}
	}
	s.notice("deletions at the end of retention: they wait", true)
	if found := s.confirmedBy("k02", begin); len(found) != 0 {
		t.Errorf("K02 has to erase %q again", found)
	}
	s.silent()
	s.handled()
	if found := s.unit.Log.Attribute(t, counted, "reason"); !strings.HasPrefix(found, "LOSSES_HANDLED_UNTIL is 20") {
		t.Errorf("the log says %q", found)
	}
	written := s.Chain.Entries("k17.loss")
	if len(written) != 4 || !slices.ContainsFunc(written, func(entry trusttest.Entry) bool {
		return strings.HasPrefix(string(entry.Fields), fmt.Sprintf(
			`{"change":"handled","kind":"legal_hold","loss":%q,"until":"20`, kept))
	}) {
		t.Errorf("evidence %+v", written)
	}
	s.notice(comparisons, false)
	s.notice("deletions at the end of retention", false)
	if found := s.kept("k18", mats); found != "" {
		t.Errorf("after everything is dealt with: %s", found)
	}
	s.silent()
}

// People have set a lost hold again and the administrator has said so. Then the same backup is put back once more, and
// the new hold is lost as well. The setting still stands, and does not speak for it.
func TestWhatIsDealtWithIsMissingAgainAfterAnotherRestore(t *testing.T) {
	s := start(t)
	putBack := s.backup()
	s.later(time.Hour)
	s.decided(lars, s.propose(mats).ID, "confirm", "active")
	putBack()
	s.notice(comparisons+lacks+": legal holds: 1", true)
	s.decided(lars, s.propose(mats).ID, "confirm", "active")
	s.pass(time.Hour)
	s.handled()
	if found := s.kept("k18", mats); found == "" {
		t.Error("the new hold keeps nothing")
	}
	s.pass(time.Hour)
	s.again(putBack)
	s.notice(comparisons+lacks+": legal holds: 2", true)
	for range 2 { // Another start changes nothing.
		if code := s.ask("k18", "checkLegalHolds", about(lena), nil); code != "halted.comparison" {
			t.Errorf("K18 asks for holds: %q", code)
		}
		s.again(func() {})
		s.notice(comparisons+lacks+": legal holds: 2", true)
	}
	if found := len(s.Chain.Entries("k17.loss")); found != 1 {
		t.Errorf("%d losses count as dealt with in the evidence", found)
	}
}

// A hold that the backup has only as a proposal keeps data again, since the second person has confirmed it. Two people
// can release it.
func TestALegalHoldIsInForceAgainAfterARestore(t *testing.T) {
	s := start(t)
	made := s.propose(mia)
	putBack := s.backup()
	s.decided(lars, made.ID, "confirm", "active")
	putBack()
	one := client.Input{Path: map[string]string{"hold": string(made.ID)}}
	var found hold
	s.wait("the hold is in force", func() bool {
		return s.call(lena, "getLegalHold", one, &found) == "" && found.State == "active"
	})
	if len(found.Steps) != 2 || found.Steps[1].Change != "confirmed" || found.Steps[1].By != lars ||
		found.Steps[1].Justification != "" {
		t.Errorf("history: %+v", found.Steps)
	}
	if found := s.kept("k16", mia); found == "" {
		t.Error("the hold keeps nothing")
	}
	s.decided(lena, made.ID, "propose_release", "release_proposed")
	s.decided(lars, made.ID, "confirm_release", "released")
	if found := s.kept("k16", mia); found != "" {
		t.Errorf("after the release: %s", found)
	}
	wanted := []string{"proposed 1 false", "confirmed 1 true", "release_proposed 1 true", "released 1 true"}
	if found := s.changes(); !slices.Equal(found, wanted) {
		t.Errorf("evidence %q", found)
	}
	s.notice(comparisons, false)
	s.silent()
}

// The entry of an opening is there before the request is kept. A comparison in between waits, so the request does not
// count as lost.
func TestAnOpeningOnItsWayIsNotLost(t *testing.T) {
	s := start(t)
	id := wire.NewID()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO data_request
			(id, kind, subject, opener, area, opened, due, ended, rejected)
			VALUES ($1, 'access', $2, $2, 'default', $3, $3, $3, true)`, string(id), string(mia), s.now())
		s.Chain.Forge(t, trusttest.Entry{
			Source: "k17", Area: "default", Purpose: privacy.Purpose, Run: wire.NewID(),
			Type: "k17.request", Version: 1, Principal: mia,
			Fields: jsontext.Value(fmt.Sprintf(`{"request":%q,"kind":"access","change":"opened"}`, id)),
		})
		time.Sleep(500 * time.Millisecond) // Long enough for some rounds of the comparison.
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s.later(time.Minute)
	if found := s.count("SELECT count(*) FROM loss"); found != 0 {
		t.Errorf("%d losses", found)
	}
}
