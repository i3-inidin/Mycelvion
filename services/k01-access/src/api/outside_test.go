package api

import (
	"encoding/json/v2"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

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
				answer := provided.Forms[operation.ID](Catalogue.New(reason))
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
