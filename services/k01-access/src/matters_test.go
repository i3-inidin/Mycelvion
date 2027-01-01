// What a person sees and changes of what belongs to them, or of what they answer for: the components that
// keep it answer through K01.

package main

import (
	"maps"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

// answering is the component that answers an operation of K01, the name of the operation there, and the
// purpose for which the person asks.
type answering struct{ component, operation, purpose string }

// ownMatters has these operations of k01.api.v1.
var ownMatters = map[string]answering{
	"agentDirectory":     {"k04", "listDirectory", "act-on-behalf"},
	"myReferrals":        {"k11", "listApprovals", "act-on-behalf"},
	"decideMyReferral":   {"k11", "decideReferral", "act-on-behalf"},
	"listUnresolved":     {"k11", "listUnresolved", "act-on-behalf"},
	"getExecution":       {"k11", "getExecution", "act-on-behalf"},
	"resolveExecution":   {"k11", "resolveExecution", "act-on-behalf"},
	"myMemory":           {"k12", "listMyMemory", "personal-memory"},
	"remember":           {"k12", "addInstruction", "personal-memory"},
	"changeMemory":       {"k12", "changeMyEntry", "personal-memory"},
	"forget":             {"k12", "deleteMyEntry", "personal-memory"},
	"myBudgets":          {"k16", "listBudgets", "personal-memory"},
	"myPrivacyRequests":  {"k17", "listRequests", "audit"},
	"privacyRequest":     {"k17", "openRequest", "audit"},
	"getPrivacyRequest":  {"k17", "getRequest", "audit"},
	"getPrivacyExport":   {"k17", "getExport", "audit"},
	"getPrivacyProof":    {"k17", "getProofPackage", "audit"},
	"reportBehaviour":    {"k21", "reportBehaviour", "operations"},
	"listIncidents":      {"k21", "listIncidents", "operations"},
	"getIncident":        {"k21", "getIncident", "operations"},
	"updateIncident":     {"k21", "updateIncident", "operations"},
	"revalidateIncident": {"k21", "revalidateIncident", "operations"},
	"listObligations":    {"k21", "listObligations", "operations"},
}

// repeatable is the header that lets somebody send a request again without doing something twice.
const repeatable = "Idempotency-Key"

func TestAPersonSeesAndChangesWhatIsTheirs(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	for id, expected := range ownMatters {
		entrance.passes(proof, id, expected)
	}
}

// passes checks that a component gets what a person sends to an operation, and they its answer as it is.
func (e *entrance) passes(proof []string, id string, expected answering) {
	e.t.Helper()
	if answer, text := e.through(proof, id, expected); text != answer {
		e.t.Errorf("%s: %s", id, text)
	}
}

// through checks that a component gets what a person sends to an operation. It returns the answer of the
// component and what the person gets.
func (e *entrance) through(proof []string, id string, expected answering) (answer, text string) {
	e.t.Helper()
	operation, _ := api.API.Operation(id)
	request, err := sample.NewRequest(operation)
	if err != nil {
		e.t.Fatal(err)
	}
	target, err := operation.URL(request.Path, request.Query)
	if err != nil {
		e.t.Fatal(err)
	}
	at := e.behind[expected.component]
	there, _ := at.contract.Operation(expected.operation)
	header := append([]string{repeatable, request.Header.Get(repeatable)}, proof...)
	answer = at.answers(there.ID, success(there))
	response, text := e.send(operation.Method, target, string(request.Body), header...)
	if response.StatusCode != success(there) {
		e.t.Fatalf("%s: status %d, %s", id, response.StatusCode, text)
	}
	asked := at.last()
	if asked.Operation.ID != there.ID || !maps.Equal(asked.Path, request.Path) ||
		string(asked.Body) != string(request.Body) ||
		asked.Header.Get(repeatable) != request.Header.Get(repeatable) || asked.Header.Get(areaHeader) != "" {
		e.t.Errorf("%s arrives as %s of %v with %s", id, asked.Operation.ID, asked.Path, asked.Body)
	}
	if asked.Call.Purpose != expected.purpose || asked.Call.Token.Subject != person {
		e.t.Errorf("%s runs as %+v", id, asked.Call)
	}
	return answer, text
}

// K17 lets the data protection officer ask for the data of other people. That has no place among the own
// matters of a person.
func TestNobodyAsksHereForTheDataOfSomebodyElse(t *testing.T) {
	entrance, proof := signedIn(t, nil)
	entrance.behind["k17"].answers("openRequest", http.StatusCreated)
	body := `{"kind":"access","subject":"p-01h2xcejqtf2nbrexx3vqjhp42"}`
	response, text := entrance.send(http.MethodPost, "/api/v1/me/requests", body,
		append([]string{repeatable, "one-request"}, proof...)...)
	if response.StatusCode != http.StatusBadRequest || failureIn(t, text)["code"] != "k01.invalid.request" {
		t.Errorf("status %d, %s", response.StatusCode, text)
	}
	if asked := entrance.behind["k17"].requests; len(asked) != 0 {
		t.Errorf("K17 gets %s", asked[0].Body)
	}
}
