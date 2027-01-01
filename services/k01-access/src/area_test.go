// For which area a request is meant, and what becomes of one that is meant for another area than that of the
// session (K01 LLD part 4, 3.2).

package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

// areaHeader has the area for which the application means a request.
const areaHeader = "Mycelvion-Area"

// tries sends something that the contract allows for an operation, with pairs of a header and its value.
func (e *entrance) tries(operation *contract.Operation, header ...string) (*http.Response, string) {
	e.t.Helper()
	request, err := sample.NewRequest(operation)
	if err != nil {
		e.t.Fatal(err)
	}
	target, err := operation.URL(request.Path, request.Query)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.send(operation.Method, target, string(request.Body), header...)
}

// Another tab can have changed the area of the session since a page has shown it. What somebody does there is
// meant for the area before, and nothing of it may get into the new one (I-15).
func TestARequestGoesOnlyIntoTheAreaForWhichItIsMeant(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	proof := []string{"Mycelvion-CSRF", own.Proof}
	status, _ := entrance.ask(http.MethodPut, "/web/v1/session/area", `{"area":"works"}`, proof...)
	if status != http.StatusOK {
		t.Fatalf("the area changes: status %d", status)
	}
	for _, operation := range api.API.Operations() {
		if _, halts := withHalts[operation.ID]; halts {
			continue
		}
		for _, each := range []struct {
			meant []string
			code  string
		}{
			{[]string{areaHeader, "default"}, "k01.conflict.area"},
			{[]string{areaHeader, "not-theirs"}, "k01.conflict.area"},
			{[]string{areaHeader, ""}, "k01.invalid.request"},
			{[]string{areaHeader, "works", areaHeader, "works"}, "k01.invalid.request"},
		} {
			header := slices.Concat([]string{repeatable, "one"}, each.meant, proof)
			if response, text := entrance.tries(operation, header...); !strings.Contains(text, `"`+each.code+`"`) {
				t.Errorf("%s with %q: status %d, %s", operation.ID, each.meant, response.StatusCode, text)
			}
		}
	}
	for component, each := range entrance.behind {
		if len(each.requests) != 0 {
			t.Errorf("%s is asked for %s", component, each.last().Operation.ID)
		}
	}
	entrance.assistant.answers("listConversations", http.StatusOK)
	response, text := entrance.open(http.MethodGet, "/api/v1/conversations")
	if response.StatusCode != http.StatusOK || entrance.assistant.last().Call.Token.Area != "works" {
		t.Errorf("in the area of the session: status %d, %s", response.StatusCode, text)
	}
}

// K01 holds nothing about halts back, whatever area the page shows. Who may halt an area is for K03, which looks at the
// area of the session.
func TestK01PassesHaltsOnForThePageOfAnyArea(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	for _, meant := range []string{"works", ""} {
		for id := range withHalts {
			entrance.reachesK14([]string{"Mycelvion-CSRF", own.Proof, areaHeader, meant}, id)
		}
	}
}
