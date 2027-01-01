package api

import (
	"maps"
	"net/http"
	"slices"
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

// What somebody means for one area must not get into another one (I-15). A new operation is under this rule
// unless somebody decides otherwise here: only halts are not, because nothing may keep an order from K14, and what
// is about the session itself.
func TestEveryRequestSaysForWhichAreaItIsMeant(t *testing.T) {
	for _, operation := range API.Operations() {
		if outside := slices.Contains(halting, operation.ID); namesArea(operation) == outside {
			t.Errorf("%s has the parameter %s: %t", operation.ID, areaHeader, !outside)
		}
	}
	for _, operation := range Web.Operations() {
		if namesArea(operation) {
			t.Errorf("%s has to work in every area", operation.ID)
		}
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
