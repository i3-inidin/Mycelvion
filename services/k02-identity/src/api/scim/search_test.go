// Tests of searches (RFC 7644, 3.4.2).

package scim_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// search asks for people.
func (s *service) search(query url.Values) reply {
	s.t.Helper()
	return s.send(http.MethodGet, users+"?"+query.Encode(), "")
}

func TestAnIDMFindsAPerson(t *testing.T) {
	running := start(t)
	id := strings.TrimPrefix(running.create(), users+"/")
	for _, filter := range []string{
		`userName eq "ada@EXAMPLE.org"`, `USERNAME EQ "Ada@example.org"`, `externalId eq "7f1c"`,
		`urn:ietf:params:scim:schemas:core:2.0:User:userName eq "ada@example.org"`,
	} {
		found := running.search(url.Values{"filter": {filter}, "attributes": {"username"}})
		first, isPerson := found.first()
		if found.text("totalResults") != "1" || !isPerson || first["id"] != id ||
			first["userName"] != "Ada@example.org" || first["emails"] != nil || first["schemas"] == nil {
			t.Errorf("%s: %+v", filter, found)
		}
	}
	found := running.search(url.Values{"attributes": {enterprise + ":manager, emails.value," + own + ":areas"}})
	if first, _ := found.first(); first["emails"] == nil || first[own] == nil || first["userName"] != nil {
		t.Errorf("chosen attributes %+v", found)
	}
	if found = running.search(url.Values{"filter": {`externalId eq "7F1C"`}}); found.text("Resources") != "[]" {
		t.Errorf("another identifier: %+v", found)
	}
	for _, filter := range []string{
		`userName co "ada"`, `userName eq "ada" and active eq true`, `title eq "Clerk"`, `userName eq ada`,
		`userName`, `emails.value eq "ada@example.org"`,
	} {
		if found := running.search(url.Values{"filter": {filter}}); found.status != http.StatusBadRequest ||
			found.text("scimType") != "invalidFilter" {
			t.Errorf("%s: %+v", filter, found)
		}
	}
}

// first returns the first resource of a list.
func (r reply) first() (map[string]any, bool) {
	list, _ := r.body["Resources"].([]any)
	if len(list) == 0 {
		return nil, false
	}
	first, isObject := list[0].(map[string]any)
	return first, isObject
}

func TestAnIDMReadsAllPeopleInPages(t *testing.T) {
	running, seen := start(t), []string{}
	for number := range 5 {
		body := fmt.Sprintf(`{"externalId": "n-%d", "userName": "user %d"}`, number, number)
		if made := running.send(http.MethodPost, users, body); made.status != http.StatusCreated {
			t.Fatalf("answer %+v", made)
		}
	}
	for start := 1; start <= 5; start++ {
		found := running.search(url.Values{
			"startIndex": {fmt.Sprint(start)}, "count": {"1"}, "excludedAttributes": {"active, meta"},
		})
		first, _ := found.first()
		if found.text("totalResults") != "5" || found.text("itemsPerPage") != "1" ||
			found.text("startIndex") != fmt.Sprint(start) || first["active"] != nil || first["meta"] != nil {
			t.Errorf("from %d: %+v", start, found)
		}
		seen = append(seen, fmt.Sprint(first["externalId"]))
	}
	if slices.Sort(seen); !slices.Equal(seen, []string{"n-0", "n-1", "n-2", "n-3", "n-4"}) {
		t.Errorf("found %v", seen)
	}
	for name, test := range map[string]struct {
		query url.Values
		found string
	}{
		"all":                   {nil, "5"},
		"from before the first": {url.Values{"startIndex": {"-3"}}, "5"},
		"more than there are":   {url.Values{"count": {"100000"}}, "5"},
		"after the last":        {url.Values{"startIndex": {"6"}}, "0"},
		"far after the last":    {url.Values{"startIndex": {"9223372036854775807"}}, "0"},
		"only their number":     {url.Values{"count": {"0"}}, "0"},
		"fewer than none":       {url.Values{"count": {"-1"}}, "0"},
	} {
		found := running.search(test.query)
		if found.status != http.StatusOK || found.text("itemsPerPage") != test.found ||
			found.text("totalResults") != "5" {
			t.Errorf("%s: %+v", name, found)
		}
	}
	if found := running.search(url.Values{"count": {"many"}}); found.status != http.StatusBadRequest {
		t.Errorf("a count that is no number: %+v", found)
	}
}
