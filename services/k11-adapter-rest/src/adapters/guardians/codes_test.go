package guardians

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
)

// Whoever reads the measurements has to tell what was never sent from what nobody knows.
func TestK15LearnsWhetherARequestWasSent(t *testing.T) {
	way := New(nil, api.Catalogue)
	refused := stopped{problem: api.Catalogue.New("halted.halt")}
	for wanted, err := range map[string]error{
		"":                          nil,
		"k11.unavailable.target":    errors.New("no connection"),
		"k11.internal.bad_response": lost{errors.New("no answer")},
		"k11.halted.halt":           refused,
	} {
		if code := way.codeOf(err); code != wanted {
			t.Errorf("%v: %q instead of %q", err, code, wanted)
		}
	}
}
