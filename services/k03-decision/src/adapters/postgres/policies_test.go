// Tests of the policy sets in a real PostgreSQL server.

package postgres_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	bob  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// surroundings are the database and those who hear of steps.
type surroundings struct {
	database *store.Store
	// failure is that of the announcement.
	failure error
}

// Message implements postgres.Announcer. The kind of a message is the change it is about.
func (s *surroundings) Message(step lifecycle.Step) (outbox.Message, error) {
	return outbox.Message{ID: wire.NewID(), Kind: string(step.Change), Content: []byte("{}")}, s.failure
}

// run carries out a statement in the database.
func (s *surroundings) run(t *testing.T, statement string) {
	t.Helper()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), statement)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// open returns an empty store.
func open(t *testing.T) (*postgres.Policies, *surroundings) {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	others := &surroundings{database: storetest.Open(t, servicetest.New(t), steps)}
	return postgres.NewPolicies(others.database, api.Catalogue, others), others
}

// content is what somebody proposes, with characters that a database could change.
func content(set string) lifecycle.Content {
	return lifecycle.Content{
		Set: set, Area: "sales", BasedOn: 3, Policies: "// Größe \"ß\" \\ \u0000 \u2028\r\n", CoDetermination: true,
		Disabled: []string{"default.read.source-rights-groups"},
		Tests:    []policy.Example{{Name: "a\tb", Expected: policy.Deny, Context: jsontext.Value(`{"amount":1.50}`)}},
		Entities: []jsontext.Value{jsontext.Value(`{"b":1,"a":2}`)},
	}
}

// next returns the step that proposes the version after the known ones.
func next(known []lifecycle.Version, content lifecycle.Content) lifecycle.Step {
	return lifecycle.Step{Change: lifecycle.ToPropose, Version: lifecycle.Version{
		Content: content, Tier: policy.Area, Number: len(known) + 1, State: lifecycle.Proposed, ProposedBy: anna,
		Hash: wire.SHA256([]byte("rules")), Changed: wire.Now(),
		Evidence: wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))},
	}}
}

// propose adds a version to a set and returns the step.
func propose(ctx context.Context, sets *postgres.Policies, set string) (lifecycle.Step, error) {
	var made lifecycle.Step
	err := sets.Change(ctx, set, func(_ context.Context, known []lifecycle.Version) (lifecycle.Step, error) {
		made = next(known, content(set))
		return made, nil
	})
	return made, err
}

func TestAVersionComesBackAsItWas(t *testing.T) {
	sets, _ := open(t)
	proposed, err := propose(t.Context(), sets, "sales")
	if err != nil {
		t.Fatal(err)
	}
	expected := proposed.Version
	if found, err := sets.Find(t.Context(), "sales", 1); err != nil || !reflect.DeepEqual(found, &expected) {
		t.Errorf("found %+v, %v, expected %+v", found, err, expected)
	}
	err = sets.Change(t.Context(), "sales", func(_ context.Context, known []lifecycle.Version) (lifecycle.Step, error) {
		// Only the content is missing in a list, so the step has none either.
		approved := known[0]
		approved.State, approved.ApprovedBy, approved.Justification = lifecycle.Approved, bob, "fine\u0000"
		approved.Changed, approved.Evidence.Sequence = wire.Now(), 8
		expected.State, expected.ApprovedBy, expected.Justification = approved.State, bob, approved.Justification
		expected.Changed, expected.Evidence.Sequence = approved.Changed, 8
		return lifecycle.Step{Change: lifecycle.ToApprove, Version: approved}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found, err := sets.Find(t.Context(), "sales", 1); err != nil || !reflect.DeepEqual(found, &expected) {
		t.Errorf("found %+v, %v, expected %+v", found, err, expected)
	}
	if found, err := sets.Find(t.Context(), "sales", 2); err != nil || found != nil {
		t.Errorf("a version that does not exist: %+v, %v", found, err)
	}
}

func TestVersionsOfAnAreaAreListedNewestFirst(t *testing.T) {
	sets, _ := open(t)
	for _, set := range []string{"works", "sales", "works"} {
		if _, err := propose(t.Context(), sets, set); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := sets.InArea(t.Context(), "sales")
	if err != nil {
		t.Fatal(err)
	}
	type place struct {
		set    string
		number int
	}
	var places []place
	for _, version := range listed {
		places = append(places, place{version.Set, version.Number})
		if version.Policies != "" || version.BasedOn != 3 || !version.CoDetermination {
			t.Errorf("listed %+v", version)
		}
	}
	if !reflect.DeepEqual(places, []place{{"sales", 1}, {"works", 2}, {"works", 1}}) {
		t.Errorf("versions %v", places)
	}
	if active, err := sets.Active(t.Context(), "sales"); err != nil || len(active) != 0 {
		t.Errorf("in force are %v, %v", active, err)
	}
	if elsewhere, err := sets.InArea(t.Context(), "works"); err != nil || len(elsewhere) != 0 {
		t.Errorf("another area has %v, %v", elsewhere, err)
	}
}

func TestStepsOfASetWaitForEachOther(t *testing.T) {
	sets, _ := open(t)
	const people = 8
	var all sync.WaitGroup
	for range people {
		all.Go(func() {
			if _, err := propose(t.Context(), sets, "sales"); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if listed, err := sets.InArea(t.Context(), "sales"); err != nil || len(listed) != people {
		t.Errorf("%d versions, %v", len(listed), err)
	}
}

func TestAFailureLeavesNothingBehind(t *testing.T) {
	sets, others := open(t)
	operation, _ := api.Decision.Operation("proposePolicySet")
	request := &server.Request{
		Operation: operation, Header: http.Header{"Idempotency-Key": {"one"}}, Body: []byte("{}"),
		Call: callctx.Call{Caller: "k01", Token: &callctx.Token{Subject: anna}},
	}
	broken := errors.New("broken")
	attempt := func(after error) error {
		_, err := sets.Once(t.Context(), request, func(ctx context.Context) (*server.Answer, error) {
			if _, err := propose(ctx, sets, "sales"); err != nil {
				return nil, err
			}
			return server.Empty(http.StatusCreated), after
		})
		return err
	}
	versions := func() int {
		listed, err := sets.InArea(t.Context(), "sales")
		if err != nil {
			t.Fatal(err)
		}
		return len(listed)
	}
	others.failure = broken
	if err := attempt(nil); !errors.Is(err, broken) || versions() != 0 {
		t.Errorf("nobody would hear of it: %v, %d versions", err, versions())
	}
	others.failure = nil
	if err := attempt(broken); !errors.Is(err, broken) || versions() != 0 {
		t.Errorf("without an answer: %v, %d versions", err, versions())
	}
	for range 2 {
		if err := attempt(nil); err != nil || versions() != 1 {
			t.Errorf("sent again: %v, %d versions", err, versions())
		}
	}
}
