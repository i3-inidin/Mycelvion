// Tests of the list of statements with the real programs.

package main

import (
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// listed returns the IDs of a page of statements. The query has names and values in turn.
func (c *caller) listed(query ...string) []wire.ID {
	c.stage.t.Helper()
	var page []retrieval.Statement
	c.must(question, "listStatements", listing(query...), &page)
	ids := []wire.ID{}
	for _, each := range page {
		ids = append(ids, each.ID)
	}
	return ids
}

func listing(query ...string) client.Input {
	values := url.Values{}
	for pair := range slices.Chunk(query, 2) {
		values.Set(pair[0], pair[1])
	}
	return client.Input{Query: values}
}

func TestAPersonListsTheStatementsThatTheyMayRead(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	first := stage.tell("Nobody pays for trips.", passage).ID
	second := stage.tell("Nobody pays for lunch.", passage).ID
	third := stage.tell("Trips need a ticket.", passage).ID
	reject := reviewing(second, knowledge.Rejected, "They do.")
	stage.writer(colleague).must(learning, "reviewStatement", reject, nil)
	person := stage.as(employee, area)
	for _, each := range []struct {
		query    []string
		expected []wire.ID
	}{
		{nil, []wire.ID{third, second, first}},
		{[]string{"limit", "2"}, []wire.ID{third, second}},
		{[]string{"limit", "2", "after", string(second)}, []wire.ID{first}},
		{[]string{"after", string(first)}, []wire.ID{}},
		{[]string{"status", "rejected"}, []wire.ID{second}},
		{[]string{"space", "handbook", "status", "proposal"}, []wire.ID{third, first}},
		{[]string{"space", "team"}, []wire.ID{}},
		{[]string{"about", "ticket"}, []wire.ID{third}},
		{[]string{"about", "lunch"}, []wire.ID{}},
	} {
		if found := person.listed(each.query...); !slices.Equal(found, each.expected) {
			t.Errorf("with %q listed are %v, expected %v", each.query, found, each.expected)
		}
	}
	if found := stage.as(colleague, area).listed(); len(found) != 3 {
		t.Errorf("a reader of the space gets %v", found)
	}
	if found := stage.as(administrator, area).listed(); len(found) != 0 {
		t.Errorf("somebody else gets %v", found)
	}
}

func TestAListStaysWithinItsToken(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	stage.tell("Nobody pays for trips.", passage)
	narrow := stage.with(callctx.Token{Subject: employee, Area: area, Scope: "read:space/team"})
	if found := narrow.listed(); len(found) != 0 {
		t.Errorf("with a token for another space: %v", found)
	}
	narrow.refuses(question, "listStatements", listing("space", "handbook"), "k09.forbidden.denied")
	person := stage.as(employee, area)
	person.refuses(question, "listStatements", listing("about", "trips", "status", "invalid"), "k09.invalid.request")
	person.refuses(question, "listStatements",
		listing("about", "trips", "after", string(wire.NewID())), "k09.invalid.request")
}
