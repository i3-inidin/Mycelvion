// Tests of who belongs to a group (K02 LLD 3.6).

package main

import (
	"fmt"
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// membersPage is a page of the answer.
type membersPage struct {
	Members []wire.Pseudonym `json:"members"`
	Next    string           `json:"next"`
}

// members asks who is in a group of an area.
func (s *stage) members(component, purpose, group, area, after string) (page membersPage, code string) {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall(purpose))
	defer cancel()
	query := url.Values{"area": {area}}
	if after != "" {
		query.Set("after", after)
	}
	code = s.call(ctx, component, "listGroupMembers", client.Input{
		Path: map[string]string{"group": group}, Query: query,
	}, &page)
	return page, code
}

// employee returns what SCIM says about somebody in some groups.
func employee(name string, active bool, groups ...string) directory.Observation {
	seen := ada(active, groups...)
	seen.Subject.ID = name
	return seen
}

func TestWhoBelongsToAGroup(t *testing.T) {
	stage := start(t)
	known := map[wire.Pseudonym]string{}
	for name, groups := range map[string][]string{
		"ada": {"g-works", "g-admins", "auditors"}, "grace": {"g-works", "g-audit"}, "mary": {"g-trade", "g-audit"},
		"joan": {"g-works", "g-admins"},
	} {
		known[stage.observe(employee(name, true, groups...)).Pseudonym] = name
	}
	stage.observe(employee("joan", false, "g-works", "g-admins"))
	for _, test := range []struct{ group, area, expected string }{
		{"g-works", "works", "[ada grace] "},
		{"g-audit", "trade", "[mary] "},
		{"policy-admins", "works", "[ada] "},
		{"auditors", "works", "[grace] "},
		{"policy-admins", "trade", "[] "},
		{"g-admins", "trade", "[] k02.invalid.not_found"},
		{"nobody", "works", "[] k02.invalid.not_found"},
	} {
		page, code := stage.members("k07", "system.group-members", test.group, test.area, "")
		names := []string{}
		for _, each := range page.Members {
			names = append(names, known[each])
		}
		slices.Sort(names)
		if found := fmt.Sprint(names, " ", code); found != test.expected || page.Next != "" {
			t.Errorf("%s in %s: %q instead of %q", test.group, test.area, found, test.expected)
		}
	}
}

func TestOnlyTwoUnitsLearnWhoBelongsToAGroup(t *testing.T) {
	stage := start(t)
	stage.observe(ada(true, "g-works"))
	for _, test := range []struct{ component, purpose, expected string }{
		{"k01", "system.messages", ""},
		{"k07", "system.group-members", ""},
		{"k01", "system.group-members", "k02.forbidden.denied"},
		{"k01-front", "system.messages", "k02.forbidden.denied"},
		{"k05", "system.messages", "k02.forbidden.edge"},
	} {
		if _, code := stage.members(test.component, test.purpose, "g-works", "works", ""); code != test.expected {
			t.Errorf("%s for %s: %q instead of %q", test.component, test.purpose, code, test.expected)
		}
	}
}

func TestALargeGroupComesInPages(t *testing.T) {
	stage := start(t)
	first := stage.observe(ada(true, "g-works"))
	inside := stage.inside()
	execute(t, inside, `INSERT INTO person (pseudonym, issuer, subject, state, source, areas, names_key,
  names_wrapped, names, version)
SELECT 'p-' || lpad(number::text, 26, '0'), issuer, 'number ' || number, state, source, areas, names_key,
  names_wrapped, names, 1
FROM person, generate_series(1, 500) AS number`)
	execute(t, inside, `INSERT INTO membership (person, group_id, source)
SELECT pseudonym, 'g-works', 'scim' FROM person ON CONFLICT DO NOTHING`)
	page, code := stage.members("k07", "system.group-members", "g-works", "works", "")
	if code != "" || len(page.Members) != 500 || page.Next != string(page.Members[499]) {
		t.Fatalf("%d members, then %q, %s", len(page.Members), page.Next, code)
	}
	last, code := stage.members("k07", "system.group-members", "g-works", "works", page.Next)
	if code != "" || len(last.Members) != 1 || last.Next != "" || slices.Contains(page.Members, last.Members[0]) {
		t.Errorf("then %+v, %s", last, code)
	}
	if !slices.Contains(slices.Concat(page.Members, last.Members), first.Pseudonym) {
		t.Error("somebody is missing")
	}
}
