package api

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

func TestEveryOperationForPeopleHasAPurpose(t *testing.T) {
	left := maps.Clone(purposes)
	for _, provided := range []*contract.Contract{API, Web} {
		for _, operation := range provided.Operations() {
			if operation.Callers() != contract.External {
				continue
			}
			if purposes[operation.ID] == "" {
				t.Errorf("%s has no purpose", operation.ID)
			}
			delete(left, operation.ID)
		}
	}
	if len(left) != 0 {
		t.Errorf("there are purposes for operations that do not exist: %v", left)
	}
}

func TestOnlyReadingNeedsNoProof(t *testing.T) {
	for _, provided := range []*contract.Contract{API, Web} {
		for _, operation := range provided.Operations() {
			reads := operation.Method == http.MethodGet
			if operation.Callers() == contract.External && changes(operation) == reads {
				t.Errorf("%s with %s: the contract asks for a proof: %t", operation.ID, operation.Method, !reads)
			}
		}
	}
}

func TestTheLogSaysWhatABrowserDoesNotSend(t *testing.T) {
	for site, expected := range map[string]bool{
		"same-origin": true, "same-site": false, "cross-site": false, "none": false,
	} {
		if found, err := fromHere(http.Header{"Sec-Fetch-Site": {site}}); found != expected || err != nil {
			t.Errorf("%s: %t, %v", site, found, err)
		}
	}
	_, err := fromHere(http.Header{})
	if failure := Catalogue.From(err); failure.Code != "k01.invalid.browser" ||
		!strings.Contains(failure.Error(), "Sec-Fetch-Site") {
		t.Errorf("without the header: %v", err)
	}
}
