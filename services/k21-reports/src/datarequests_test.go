// Tests of what K21 hands over and erases when a person asks for it (K21 LLD 2.5).

package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/api"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// involve lets a person answer for the agent, report it, and close its incident with a note. It returns
// the report and the incident when everybody has heard of it.
func (s *stage) involve(person wire.Pseudonym) (said, about wire.ID) {
	s.t.Helper()
	s.register.handOver(person)
	telling := report("agent", agent)
	telling.by = person
	var made taken
	s.must(telling, &made)
	about = s.listed(person, nil)[0].ID
	closing := map[string]any{"state": "closed", "resolution": "fixed", "note": "it was my mistake"}
	s.must(handled(person, about, closing), nil)
	s.wait("all messages", func() bool { return s.count("SELECT count(*) FROM outbox") == 0 })
	return made.ID, about
}

// mentions counts the rows that name a person, without the requests of K17 themselves.
func (s *stage) mentions(person wire.Pseudonym) int64 {
	s.t.Helper()
	return s.count(`SELECT (SELECT count(*) FROM signal WHERE strpos(signal::text, $1) > 0)
  + (SELECT count(*) FROM incident WHERE strpos(incident::text, $1) > 0)
  + (SELECT count(*) FROM consequence WHERE strpos(consequence::text, $1) > 0)
  + (SELECT count(*) FROM obligation WHERE strpos(obligation::text, $1) > 0)
  + (SELECT count(*) FROM once WHERE strpos(caller, $1) > 0)
  + (SELECT count(*) FROM outbox WHERE position(convert_to($1, 'UTF8') IN content) > 0)`, string(person))
}

// reminds lets the admission of the agent end soon, so that its owner and its deputy have to renew it.
func (r *traffic) reminds() obligations.Obligation {
	r.stage.t.Helper()
	told := admission("admitted", "")
	told["valid_until"] = inDays(10)
	r.tell("k04", "k04.admission.changed", told)
	r.stage.wait("the reminder", func() bool { return r.stage.renewal().Reference == registered })
	return r.stage.renewal()
}

// renewal returns the renewal that the owner sees.
func (s *stage) renewal() obligations.Obligation {
	s.t.Helper()
	return s.owed(owner, "")[obligations.RenewAdmission]
}

// exported returns what K17 gets for a person who asks for their data.
func (r *traffic) exported(person wire.Pseudonym) []personal.Record {
	t := r.stage.t
	t.Helper()
	asked := r.office.Open(t, privacy.Access, person)
	r.office.Confirmed(t, asked, 1)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	var page personal.Page
	input := client.Input{Path: map[string]string{"request": string(asked)}}
	if _, err := r.stage.client("k17", "").Call(ctx, "exportIncidents", input, &page); err != nil {
		t.Fatal(err)
	}
	return page.Records
}

func TestK21KeepsTheRulesOfHolders(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	privacytest.Check(t, stage.Installation, stage.Collector, traffic.office, privacytest.Component{
		Workload: "k21", Address: stage.address, Contract: api.Incidents, Report: stage.unit.Report,
		Give: func(_ *testing.T, person wire.Pseudonym) { stage.involve(person) },
		Has:  func(_ *testing.T, person wire.Pseudonym) bool { return stage.mentions(person) > 0 },
	})
}

// People get what names them and their own words, but not what somebody else wrote or who else is named.
func TestWhatPeopleGet(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	var made taken
	stage.must(report("agent", agent), &made)
	about, owed := stage.listed(owner, nil)[0], traffic.reminds()
	stage.must(handled(owner, about.ID, acknowledging), nil)
	reported := personal.Record{
		ID: made.ID, What: personal.Report, Kind: signals.Reported, Subject: signals.Subject{Agent: agent},
		Time: about.LastSignal, Incident: about.ID, Run: some, Description: "it sends everything twice",
	}
	known := personal.Record{
		ID: about.ID, What: personal.Incident, Kind: signals.Reported, Time: about.Opened, Owner: true,
		Subject: signals.Subject{Agent: agent, Area: "works"}, State: string(incidents.Acknowledged),
	}
	noted := known
	noted.Note = "looking at it"
	renews := personal.Record{
		ID: owed.ID, What: personal.Obligation, Kind: signals.Kind(obligations.RenewAdmission), Due: owed.Due,
		Subject: signals.Subject{Reference: registered, Area: "works"}, State: string(obligations.Open),
	}
	for person, want := range map[wire.Pseudonym][]personal.Record{
		colleague: {reported}, owner: {noted, renews}, deputy: {known, renews}, auditor: {},
	} {
		if got := traffic.exported(person); !slices.Equal(got, want) {
			t.Errorf("%s gets\n%+v\ninstead of\n%+v", person, got, want)
		}
	}
	for person, want := range map[wire.Pseudonym]string{colleague: "partial", auditor: "nothing_held"} {
		asked := traffic.office.Open(t, privacy.Rectification, person)
		if said := traffic.office.Confirmed(t, asked, 1); said.Result != want {
			t.Errorf("%s wants something corrected: %q", person, said.Result)
		}
	}
}

func TestAnExportHasPages(t *testing.T) {
	stage := start(t)
	stage.rules()
	stage.must(report("agent", agent), nil)
	stage.change(`INSERT INTO signal (id, incident, group_key, time, content, reporter)
SELECT overlay(id PLACING lpad(to_hex(number), 12, '0') FROM 25), incident, group_key, time, content, reporter
FROM signal, generate_series(1, 200) AS number`)
	page := func(after wire.ID) (found personal.Page) {
		err := stage.own().Read(t.Context(), func(tx pgx.Tx) (err error) {
			found, err = postgres.People{}.Export(t.Context(), tx, colleague, after)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	first := page("")
	rest := page(first.Next)
	if len(first.Records) != 200 || len(rest.Records) != 1 || rest.Next != "" ||
		rest.Records[0].ID <= first.Records[199].ID {
		t.Errorf("%d records, then %d, then %q", len(first.Records), len(rest.Records), rest.Next)
	}
}

// What is about an agent stays, without the person and their words. The proof does not say who it was.
func TestWhatAnErasureLeaves(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	owed := traffic.reminds()
	reported, about := stage.involve(deputy)
	asked := traffic.office.Open(t, privacy.Erasure, deputy)
	if said := traffic.office.Confirmed(t, asked, 1); said.Result != "done" || len(said.Evidence) != 1 {
		t.Errorf("confirmed %+v", said)
	}
	var left desk.Detail
	stage.must(request{by: admin, operation: "getIncident", incident: about}, &left)
	if found := left.Incident; found.State != incidents.Closed || found.Resolution != incidents.Fixed ||
		found.Note != "" || !slices.Equal(found.Owners, []wire.Pseudonym{owner}) {
		t.Errorf("incident %+v", found)
	}
	if signal := left.Signals[0]; signal.ID != reported || signal.Run != some || signal.Description != "" {
		t.Errorf("report %+v", signal)
	}
	if found := stage.renewal(); found.ID != owed.ID || !slices.Equal(found.Owners, []wire.Pseudonym{owner}) {
		t.Errorf("obligation %+v", found)
	}
	proven := stage.Chain.Entries("k21.erasure")
	if len(proven) != 1 || strings.Contains(fmt.Sprintf("%+v", proven[0]), string(deputy)) {
		t.Fatalf("proven %+v", proven)
	}
	want := map[string]any{
		"request": asked, "reports": []wire.ID{reported}, "notes": []wire.ID{about}, "incidents": []wire.ID{about},
		"obligations": []wire.ID{owed.ID}, "answers": true,
	}
	if found := fields(t, proven[0]); fmt.Sprint(found) != fmt.Sprint(want) {
		t.Errorf("proven %v instead of %v", found, want)
	}
}

func TestAnErasureWaitsForItsProof(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	stage.involve(colleague)
	stage.Chain.Fail("halted.provider")
	asked := traffic.office.Open(t, privacy.Erasure, colleague)
	privacytest.AwaitNotice(t, stage.unit.Report, true)
	if stage.mentions(colleague) == 0 {
		t.Error("something is erased without its proof")
	}
	stage.Chain.Fail("")
	if said := traffic.office.Confirmed(t, asked, 1); said.Result != "done" || stage.mentions(colleague) > 0 {
		t.Errorf("then confirmed %+v", said)
	}
}

// An incident that somebody changes at this moment comes later; everything else does not wait for it.
func TestAnErasureComesBackToABusyIncident(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	stage.involve(colleague)
	var asked wire.ID
	err := stage.own().Write(t.Context(), func(tx pgx.Tx) error {
		const busy = "SELECT pg_advisory_xact_lock(hashtextextended(group_key, 0)) FROM incident"
		if _, err := tx.Exec(t.Context(), busy); err != nil {
			return err
		}
		asked = traffic.office.Open(t, privacy.Erasure, colleague)
		stage.wait("the report without its author", func() bool {
			return stage.count("SELECT count(*) FROM signal WHERE reporter = $1", string(colleague)) == 0
		})
		if stage.count("SELECT count(*) FROM incident WHERE author = $1", string(colleague)) == 0 {
			t.Error("the erasure changes an incident that somebody else has")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if said := traffic.office.Confirmed(t, asked, 1); said.Result != "done" || stage.mentions(colleague) > 0 {
		t.Errorf("confirmed %+v", said)
	}
}
