// Tests of who gets tokens for whom in the stand.

package containers

import (
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

func TestTheStandGetsTheTokensThatItsChecksNeed(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	stand := New(units, t.TempDir(), "test", []string{"k01", "k01-front", "k07", "k08", "k10", "k18-former"})
	for _, each := range []struct {
		workload, component string
		expected            bool
	}{
		{"k01", "k05", true},
		{"k01", "k08", true}, // the stand plays whoever has called K08
		{"k05", "k09", true},
		{"k07", "k02", true}, // whether or not K07 has a unit that calls K02
		{"k02", "k03", true},
		{"k18-former", "k02", false},
		{"k01", "k01-front", false},
	} {
		if found := stand.GivesTokens(each.workload, each.component); found != each.expected {
			t.Errorf("tokens of %s for %s: %t", each.workload, each.component, found)
		}
	}
	document, err := json.Marshal(map[string]any{
		"areas": []string{"default"}, "connections": []string{}, "audiences": stand.audiences,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := units.Contract(identityConfiguration).CheckDocument(document); err != nil {
		t.Errorf("K02 would not take the list: %v", err)
	}
}
