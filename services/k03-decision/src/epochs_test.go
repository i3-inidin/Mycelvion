// Tests of an evidence chain that has lost entries and goes on in a new epoch (K13 LLD 6.1).

package main

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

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
