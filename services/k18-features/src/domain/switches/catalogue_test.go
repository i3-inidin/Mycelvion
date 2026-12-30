// Tests of the catalogue that a release ships.

package switches_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

func TestTheShippedCatalogueSaysWhoEnforcesWhat(t *testing.T) {
	catalogue, err := switches.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	for component, expected := range map[string][]string{
		"k03": {"people.manager-absence-read"},
		"k20": {"front.contact-verification", "front.verify-magic-link"},
		"k05": nil,
	} {
		if got := catalogue.EnforcedBy(component); !slices.Equal(got, expected) {
			t.Errorf("%s enforces %v, expected %v", component, got, expected)
		}
	}
	if len(catalogue.HardLimits) == 0 || len(catalogue.Names()) != len(catalogue.Features) {
		t.Errorf("%d features, %d hard limits", len(catalogue.Features), len(catalogue.HardLimits))
	}
}

func TestACatalogueThatK18CannotFollowIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"that is on by default": `{"version": "0.4.0", "content": {"features": [{"id": "a.b", "default": "on"}]}}`,
		"without a default":     `{"version": "0.4.0", "content": {"features": [{"id": "a.b"}]}}`,
		"without a version":     `{"content": {"features": []}}`,
		"that is no JSON":       `features:`,
	} {
		if catalogue, err := switches.Read([]byte(text)); err == nil {
			t.Errorf("a catalogue %s is taken: %+v", name, catalogue)
		}
	}
}
