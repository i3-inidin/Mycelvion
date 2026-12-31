// What the check of the way of knowledge accepts, and what it does not.

package checks

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestEverythingWantedAndNothingElseIsFound(t *testing.T) {
	open, hidden := []wire.ID{"open"}, []wire.ID{"hidden"}
	for name, test := range map[string]struct {
		found []wire.ID
		fault bool
	}{
		"what it should":     {[]wire.ID{"other", "open"}, false},
		"nothing":            {nil, true},
		"what nobody may":    {[]wire.ID{"open", "hidden"}, true},
		"only what must not": {hidden, true},
	} {
		if err := compare("somebody finds", test.found, open, hidden); (err != nil) != test.fault {
			t.Errorf("%s: %v", name, err)
		}
	}
}
