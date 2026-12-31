// Tests of a database that somebody changes behind the back of the running unit: the evidence chain knows
// better.

package main

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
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
	first.sql("UPDATE policy_version SET state = 'superseded' WHERE number = 1",
		"UPDATE policy_version SET state = 'active' WHERE number = 2")
	first.hears("deny")
	second.hears("deny")
}

// wrong returns what the unit says to Bob about the sets of the area that are not as the evidence chain says.
func (s *stage) wrong() string {
	s.t.Helper()
	var listed []policySet
	if refused := s.manage(bob, "listPolicySets", client.Input{}, &listed); refused.Code != "" {
		s.t.Fatal(refused.Code)
	}
	var found []string
	for _, each := range listed {
		if each.Disputed != "" {
			found = append(found,
				fmt.Sprintf("version %d of %s is %s: %s", each.Version, each.Set, each.State, each.Disputed))
		}
	}
	return strings.Join(found, "\n")
}

// releases checks that Bob may end the halt of an agent, as K14 asks.
func (s *stage) releases() {
	s.t.Helper()
	calls := s.calls("k14", callctx.Token{Subject: bob, Area: "sales"})
	decided, err := decision.NewClient(calls, servicetest.Catalogue(s.t, "k14")).Decide(under(s.t, "operations"),
		decision.Question{Action: "halt.release", Resource: decision.Resource{
			Type: "HaltScope", ID: "agent/a-01h2xcejqtf2nbrexx3vqjhp44", Attributes: map[string]any{"scope": "agent"},
		}})
	if err != nil || !decided.Allowed() {
		s.t.Errorf("Bob cannot end a halt: %+v, %v", decided, err)
	}
}

// Who administers policy sets and who stops does not depend on the rules of the area. So its people can still end
// a halt, see what is wrong, and put the area right: with the version that the chain has in force, or with a new
// one when the database has lost everything.
func TestPeoplePutTheirAreaRight(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	stage.directory.change(bob, "groups", []string{"policy-admins", "halt-operators"})
	for index, content := range []map[string]any{proposal(), closed()} {
		stage.approve(content)
		if _, refused := stage.activate(index+1, "active"); refused.Code != "" {
			t.Fatal(refused.Code)
		}
	}
	if found := stage.wrong(); found != "" {
		t.Errorf("wrong are %s", found)
	}

	stage.sql("UPDATE policy_version SET state = 'superseded' WHERE number = 2",
		"UPDATE policy_version SET state = 'active' WHERE number = 1")
	stage.hears(contradiction)
	stage.releases()
	if found := stage.wrong(); !strings.HasPrefix(found, "version 2 of sales is superseded: ") ||
		!strings.Contains(found, "\nversion 1 of sales is active: ") ||
		!strings.HasSuffix(found, "version 2 of sales is in force, not version 1") {
		t.Errorf("wrong is %s", found)
	}
	if _, refused := stage.activate(2, "rollback"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	stage.hears("deny")

	stage.sql("DELETE FROM policy_version")
	stage.hears(contradiction)
	stage.releases()
	if found := stage.wrong(); !strings.HasPrefix(found, "version 2 of sales is active: ") ||
		!strings.HasSuffix(found, "but the area does not have it") {
		t.Errorf("wrong is %s", found)
	}
	stage.replaces(2)
	stage.hears("allow")
	if found := stage.wrong(); found != "" {
		t.Errorf("wrong are still %s", found)
	}
}

// replaces lets people put the version after the last one into force, which is based on that. Nobody can base it
// on none, but whoever tries learns the right one.
func (s *stage) replaces(last int) {
	s.t.Helper()
	next := proposal()
	if _, refused := s.propose(rand.Text(), next); refused.Code != "k03.conflict.version" ||
		!strings.Contains(refused.Detail, fmt.Sprintf("based_on must be %d", last)) {
		s.t.Errorf("a version based on none: %q, %q", refused.Code, refused.Detail)
	}
	next["based_on"] = last
	if steps := s.approve(next); steps[0].Version != last+1 {
		s.t.Errorf("the new version is %d", steps[0].Version)
	}
	if _, refused := s.activate(last+1, "active"); refused.Code != "" {
		s.t.Fatal(refused.Code)
	}
}

// The evidence chain agrees with the version, but the database does not have the signature with which K03 has put
// it into force. When no instance runs any more, a new one still says who may end a halt, decides in the other
// areas, and lets people put this one right.
func TestAWrongSignatureHaltsOnlyItsArea(t *testing.T) {
	last := salespeople(t, trusttest.New(t), nil)
	last.directory.change(bob, "groups", []string{"policy-admins", "halt-operators"})
	last.approve(proposal())
	if _, refused := last.activate(1, "active"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	elsewhere := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	for number, signature := range []string{"", `{"signatures":[]}`, "changed"} {
		last.sql("UPDATE policy_version SET signature = '" + signature + "' WHERE state = 'active'")
		last.hears(contradiction)
		if err := last.unit.Stop(); err != nil {
			t.Fatal(err)
		}
		last = last.another()
		last.hears(contradiction)
		if _, err := last.asks(dora).Decide(under(t, answering), elsewhere); err != nil {
			t.Errorf("another area halts as well: %v", err)
		}
		last.releases()
		if report := last.unit.Report(); !strings.Contains(fmt.Sprint(report.Notices), "area sales: ") {
			t.Errorf("the health report has %+v", report)
		}
		wrong := fmt.Sprintf("version %d of sales is active: ", number+1)
		if found := last.wrong(); !strings.HasPrefix(found, wrong) || !strings.Contains(found, "no valid signature") {
			t.Errorf("wrong is %s", found)
		}
		last.replaces(number + 1)
		last.hears("allow")
		if found := last.wrong(); found != "" {
			t.Errorf("wrong are still %s", found)
		}
	}
}

// After a restore the database can have an older version in force and not know the one after it.
func TestPeopleReplaceAVersionThatTheDatabaseHasLost(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	for index, content := range []map[string]any{proposal(), closed()} {
		stage.approve(content)
		if _, refused := stage.activate(index+1, "active"); refused.Code != "" {
			t.Fatal(refused.Code)
		}
	}
	stage.sql("DELETE FROM policy_version WHERE number = 2", "UPDATE policy_version SET state = 'active'")
	stage.hears(contradiction)
	if found := stage.wrong(); !strings.HasPrefix(found, "version 2 of sales is active: ") ||
		!strings.Contains(found, "\nversion 1 of sales is active: ") {
		t.Errorf("wrong is %s", found)
	}
	stage.replaces(2)
	stage.hears("allow")
	if found := stage.wrong(); found != "" {
		t.Errorf("wrong are still %s", found)
	}
}

// An instance that knows that the rules have changed, but not how, is not ready. Whoever asks it nevertheless
// whether somebody may end a halt gets an answer. After 4.5 minutes without the database it is the same.
func TestAHaltEndsWhileTheUnitDoesNotKnowTheRules(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	stage.directory.change(bob, "groups", []string{"halt-operators"})
	stage.sql("ALTER TABLE policy_version RENAME TO unreadable")
	stage.hears("k03.halted.policy_version")
	if report := stage.unit.Report(); report.Ready || !strings.Contains(fmt.Sprint(report.Reasons), "rules in force") {
		t.Errorf("the health report has %+v", report)
	}
	stage.releases()
	stage.sql("ALTER TABLE unreadable RENAME TO policy_version")
	stage.hears("deny")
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
