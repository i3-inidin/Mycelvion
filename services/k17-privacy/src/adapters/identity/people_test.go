// Tests of who can be named in an area. The questions to K02 are part of the tests of the unit.

package identity

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestWhoBelongsToAnArea(t *testing.T) {
	here, other := []wire.Area{"sales", "default"}, []wire.Area{"sales"}
	for name, each := range map[string]struct {
		facts   facts
		belongs bool
	}{
		"a person of the area":              {facts{Kind: "person", State: "active", Areas: here}, true},
		"a person who is suspended":         {facts{Kind: "person", State: "suspended", Areas: here}, true},
		"a person of another area":          {facts{Kind: "person", State: "active", Areas: other}, false},
		"a person without an area":          {facts{Kind: "person", State: "active"}, false},
		"somebody who has left":             {facts{Kind: "person", State: "deprovisioned"}, true},
		"somebody who has left another one": {facts{Kind: "person", State: "deprovisioned", Areas: other}, false},
		"somebody who is erased":            {facts{Kind: "person", State: "erased", Areas: here}, false},
		"an agent":                          {facts{Kind: "agent", State: "active", Areas: here}, false},
	} {
		if each.facts.belongs("default") != each.belongs {
			t.Errorf("%s belongs to it: %t", name, !each.belongs)
		}
	}
}
