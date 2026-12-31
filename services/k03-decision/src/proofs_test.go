// Tests of a database that somebody changes behind the back of the running unit: the evidence chain knows
// better.

package main

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/postgres"
)

// contradiction is the code with which an area halts whose policy sets are not those of the evidence chain.
const contradiction = "k03.halted.consistency"

// sql changes the database behind the back of the unit. Then it lets every instance load the rules.
func (s *stage) sql(statements ...string) {
	s.t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		s.t.Fatal(err)
	}
	direct, err := storetest.OpenWith(s.t, s.Installation, s.settings, steps)
	if err != nil {
		s.t.Fatal(err)
	}
	err = direct.Write(s.t.Context(), func(tx pgx.Tx) error {
		for _, statement := range append(statements, "UPDATE rollout SET generation = generation + 1") {
			if _, err := tx.Exec(s.t.Context(), statement); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// hears waits until Anna gets an answer in the area sales.
func (s *stage) hears(expected string) {
	s.t.Helper()
	got := s.answer()
	for end := time.Now().Add(patience); got != expected && time.Now().Before(end); got = s.answer() {
		time.Sleep(50 * time.Millisecond)
	}
	if got != expected {
		s.t.Errorf("Anna gets %q instead of %q", got, expected)
	}
}

// An older version has a valid signature as well. Only the evidence chain knows that it is not the one in
// force. So its area halts, also on an instance that starts, and the other areas go on.
func TestAnOlderVersionInTheDatabaseDecidesNothing(t *testing.T) {
	first := salespeople(t, trusttest.New(t), nil)
	for index, content := range []map[string]any{proposal(), closed()} {
		first.approve(content)
		if _, refused := first.activate(index+1, "active"); refused.Code != "" {
			t.Fatal(refused.Code)
		}
	}
	first.sql("UPDATE policy_version SET state = 'superseded' WHERE number = 2",
		"UPDATE policy_version SET state = 'active' WHERE number = 1")
	first.hears(contradiction)
	second := first.another()
	elsewhere := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	for _, each := range []*stage{first, second} {
		each.hears(contradiction)
		if _, err := each.asks(dora).Decide(under(t, answering), elsewhere); err != nil {
			t.Errorf("another area halts as well: %v", err)
		}
	}
	if _, refused := second.activate(2, "rollback"); refused.Code != contradiction {
		t.Errorf("somebody changes the rules in the area: %q", refused.Code)
	}

	first.sql("UPDATE policy_version SET state = 'superseded' WHERE number = 1",
		"UPDATE policy_version SET state = 'active' WHERE number = 2")
	first.hears("deny")
	second.hears("deny")
}

// That two people stand behind a version says the evidence chain. It also knows the numbers of versions that
// the database has lost.
func TestNobodyApprovesInTheDatabase(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	if _, refused := stage.propose("one", proposal()); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	stage.sql("UPDATE policy_version SET state = 'approved', approved_by = '" + string(bob) + "'")
	if _, refused := stage.activate(1, "active"); refused.Code != contradiction {
		t.Errorf("a version that nobody has approved: %q", refused.Code)
	}
	if entries := stage.Chain.Entries("k03.policy-set"); len(entries) != 1 || stage.reads() {
		t.Errorf("%d entries, and the rules have changed", len(entries))
	}
	stage.sql("DELETE FROM policy_version")
	if next, refused := stage.propose("two", proposal()); next.Version != 2 {
		t.Errorf("the next version is %d, %s", next.Version, refused.Code)
	}
}
