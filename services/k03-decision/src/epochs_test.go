// Tests of an evidence chain that has lost entries and goes on in a new epoch (K13 LLD 6.1).

package main

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// asksToLook checks that the log of the instance names a version from before a loss.
func (s *stage) asksToLook(version string) {
	s.t.Helper()
	const message = "the evidence chain has lost entries, look whether this is still the right version of the area"
	if said := s.unit.Log.Attribute(s.t, message, "reason"); !strings.HasPrefix(said, version) {
		s.t.Errorf("the log says %q instead of %q", said, version)
	}
}

// What was written before the loss still counts, on every instance, and what comes after it as well.
func TestRulesOutliveANewEpoch(t *testing.T) {
	first := salespeople(t, trusttest.New(t), nil)
	for index, content := range []map[string]any{proposal(), closed()} {
		first.approve(content)
		if _, refused := first.activate(index+1, "active"); refused.Code != "" {
			t.Fatal(refused.Code)
		}
	}
	first.hears("deny")
	first.Chain.Lose(len(first.Chain.Entries("")))
	first.sql()
	second := first.another()
	for _, each := range []*stage{first, second} {
		each.hears("deny")
		each.asksToLook("version 2 of sales")
		if found := each.wrong(); found != "" {
			t.Errorf("after the loss %s", found)
		}
	}

	first.replaces(2)
	first.hears("allow")
	second.hears("allow")
	first.Chain.Lose(0)
	first.sql()
	for _, each := range []*stage{first, second, first.another()} {
		each.hears(contradiction)
		if found := each.wrong(); !strings.Contains(found, "nobody has proposed version 3 of sales") {
			t.Errorf("version 3 was lost, but wrong is %q", found)
		}
	}
	if _, refused := first.activate(2, "rollback"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	first.hears("deny")
	second.hears("deny")
}

// The database and the evidence chain come back from the same backup. Nothing contradicts anything then, so the
// version before decides. Only the log says that people have to look (LLD 5.4).
func TestARestoreOfDatabaseAndChainIsInTheLog(t *testing.T) {
	first := salespeople(t, trusttest.New(t), nil)
	first.approve(proposal())
	if _, refused := first.activate(1, "active"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	first.hears("allow")
	backup := len(first.Chain.Entries(""))
	first.approve(closed())
	if _, refused := first.activate(2, "active"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	first.hears("deny")
	first.Chain.Lose(backup)
	first.sql("UPDATE policy_version SET state = 'superseded' WHERE number = 2",
		"UPDATE policy_version SET state = 'active' WHERE number = 1")
	for _, each := range []*stage{first, first.another()} {
		each.hears("allow")
		each.asksToLook("version 1 of sales")
	}
}
