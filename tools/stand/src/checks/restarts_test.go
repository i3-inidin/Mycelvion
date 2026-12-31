// Every start after an end counts once.

package checks

import (
	"strings"
	"testing"
)

func TestEveryRestartIsCountedOnce(t *testing.T) {
	account := &restarts{}
	account.begin(map[string]int{"engine": 2})
	account.after(outage{name: "K22", away: []string{"k22"}}, map[string]int{"engine": 2})
	account.after(outage{name: "the database", away: []string{"k18-database"}}, map[string]int{"engine": 5})
	account.after(outage{name: "the engine", away: []string{"engine"}}, map[string]int{"engine": 4, "store": 1})
	hanging := outage{name: "one that hangs", away: []string{"engine"}, hangs: true}
	account.after(hanging, map[string]int{"engine": 5, "store": 1})
	account.after(outage{name: "everything"}, map[string]int{"engine": 7})
	expected := []string{
		"| everything before the first outage | engine | 2 |",
		"| the database | engine | 3 |",
		"| the engine | engine | 4 |",
		"| the engine | store | 1 |",
		"| one that hangs | engine | 1 |",
		"| everything | engine | 7 |",
	}
	if found := account.table.String(); found != strings.Join(expected, "\n")+"\n" {
		t.Errorf("the account is\n%s", found)
	}
}

func TestAnEmptyAccountSaysSo(t *testing.T) {
	account := &restarts{}
	account.begin(nil)
	if text := account.text(); strings.Contains(text, "|") || text == "" {
		t.Errorf("the account is %q", text)
	}
}
