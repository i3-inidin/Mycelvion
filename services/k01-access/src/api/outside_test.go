package api

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

// answers are the errors that somebody with a session can get from every operation before its handler is
// asked: from the admission, and from the halt gate of the server.
var answers = []string{"forbidden.signed_out", "forbidden.foreign_page", "halted.halt_state"}

// fromSession are those from the operations for which K01 opens the session and counts the call. It may need a
// new token from K02 for that.
var fromSession = []string{
	"unavailable.too_many", "unavailable.provider", "unavailable.configuration", "halted.provider",
	"internal.bad_response",
}

// refusals are the errors that the server raises by itself, before or instead of the handler (package
// server of go-service). Strangers can cause all but the last two at will.
var refusals = []string{
	"invalid.request", "unavailable.overloaded", "unavailable.deadline", "internal.unexpected",
}

// An error in a form that the contract does not have leaves as a problem, and as an error in the log.
func TestStrangersGetEveryErrorInTheFormOfTheContract(t *testing.T) {
	seen := 0
	for _, provided := range Outside(Services{}) {
		for _, operation := range provided.Contract.Operations() {
			if operation.Callers() != contract.Anonymous {
				continue
			}
			seen++
			if provided.Handlers[operation.ID] == nil {
				t.Errorf("%s is not built", operation.ID)
			}
			for _, reason := range refusals {
				form := provided.Forms[operation.ID]
				if made, own := provided.FormFor[operation.ID]; own {
					form = made(httptest.NewRequestWithContext(t.Context(), http.MethodGet, operation.Path, nil))
				}
				answer := form(Catalogue.New(reason))
				content := answer.Raw
				if answer.Body != nil {
					encoded, err := json.Marshal(answer.Body)
					if err != nil {
						t.Fatal(err)
					}
					content = encoded
				}
				if err := operation.CheckResponse(answer.Status, answer.MediaType, content); err != nil {
					t.Errorf("%s with %s: %v", operation.ID, reason, err)
				}
			}
		}
	}
	if seen < len(Identity.Operations())+len([]string{"signIn", "signedIn", assetOperation}) {
		t.Errorf("only %d operations are for strangers", seen)
	}
}

// Whoever writes a program against the contract has to find every error there. No answer fails when it does
// not, because a problem is allowed everywhere, so only this test can tell.
func TestTheContractsNameEveryErrorBeforeTheHandler(t *testing.T) {
	for _, provided := range []*contract.Contract{Web, API} {
		for _, operation := range provided.Operations() {
			for _, reason := range before(operation) {
				status := strconv.Itoa(Catalogue.New(reason).Status)
				if _, named := operation.Responses[status]; !named {
					t.Errorf("%s can answer %s, but the contract has no %s for it", operation.ID, reason, status)
				}
			}
		}
	}
}

// before returns the errors that an operation can answer without its handler.
func before(operation *contract.Operation) []string {
	if operation.Callers() == contract.Anonymous {
		return refusals
	}
	if slices.Contains(alone, operation.ID) {
		return slices.Concat(refusals, answers)
	}
	found := slices.Concat(refusals, answers, fromSession)
	if namesArea(operation) {
		found = append(found, "conflict.area")
	}
	return found
}
