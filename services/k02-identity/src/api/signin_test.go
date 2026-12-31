// Tests of what a person reads at K02 itself (K02 LLD part 4, 3).

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
)

func TestThePageSaysWhatAPersonCanDo(t *testing.T) {
	for reason, wanted := range map[string]struct {
		status int
		text   string
	}{
		"invalid.request":      {http.StatusBadRequest, "start again"},
		"forbidden.denied":     {http.StatusBadRequest, "start again"},
		"halted.provider":      {http.StatusServiceUnavailable, "The platform is paused."},
		"unavailable.provider": {http.StatusServiceUnavailable, "try again later"},
		"internal.unexpected":  {http.StatusInternalServerError, "an error in the platform"},
	} {
		failure := api.Catalogue.New(reason)
		failure.Detail = "run 7"
		answer := api.Page(failure)
		text := string(answer.Raw)
		if answer.Status != wanted.status || !strings.Contains(text, wanted.text) {
			t.Errorf("%s: %d %q", reason, answer.Status, text)
		}
		if !strings.Contains(text, "For your administrator: run 7") {
			t.Errorf("%s: no word for the administrator in %q", reason, text)
		}
	}
}
