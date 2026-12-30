package entries_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

// remembered is a store, the newest entry first.
var remembered = []entries.Entry{
	{Level: entries.UserGeneral, Text: "always, new"},
	{Level: entries.UserCustomer, Text: "for 4711, new", Scope: entries.Scope{CustomerRef: "crm:4711"}},
	{Level: entries.UserCustomer, Text: "for 4712", Scope: entries.Scope{CustomerRef: "crm:4712"}},
	{Level: entries.UserCustomer, Text: "for 4711, old", Scope: entries.Scope{CustomerRef: "crm:4711"}},
	{Level: entries.UserGeneral, Text: "always, old"},
}

func TestWhatAppliesAndInWhichOrder(t *testing.T) {
	both := []string{entries.UserGeneral, entries.UserCustomer}
	for _, each := range []struct {
		levels   []string
		customer string
		wanted   string
	}{
		{both, "crm:4711", "for 4711, new|for 4711, old|always, new|always, old"},
		{both, "crm:4713", "always, new|always, old"},
		{both, "", "always, new|always, old"},
		{[]string{entries.UserCustomer}, "crm:4712", "for 4712"},
		{[]string{entries.UserGeneral}, "crm:4711", "always, new|always, old"},
		{[]string{"team"}, "crm:4711", ""},
	} {
		found := []string{}
		for _, entry := range (entries.Question{Levels: each.levels, CustomerRef: each.customer}).Applying(remembered) {
			found = append(found, entry.Text)
		}
		if got := strings.Join(found, "|"); got != each.wanted {
			t.Errorf("%v for %q: %s", each.levels, each.customer, got)
		}
	}
}

// Nobody can take a store that stayed closed for an empty one.
func TestARecallSaysWhatIsMissing(t *testing.T) {
	question := entries.Question{Levels: []string{"team", entries.UserGeneral, entries.UserCustomer}}
	for _, each := range []struct {
		missing []string
		wanted  string
	}{
		{nil, "complete"}, {question.Shared(), "partial"}, {question.Personal(), "partial"},
		{question.Levels, "unavailable"},
	} {
		var recall entries.Recall
		recall.Without(each.missing, "k12.halted.keys")
		recall.Answer(question)
		if recall.Completeness != each.wanted || len(recall.Missing) != len(each.missing) {
			t.Errorf("without %v the recall is %+v", each.missing, recall)
		}
	}
}
