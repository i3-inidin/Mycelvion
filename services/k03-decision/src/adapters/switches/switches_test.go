package switches

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// The catalogue of K18 and the shipped rules are two contracts about the same features.
func TestTheCatalogueNamesTheFeaturesOfTheShippedRules(t *testing.T) {
	enforced, err := Enforced()
	if err != nil {
		t.Fatal(err)
	}
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	sets, err := product.With()
	if err != nil {
		t.Fatal(err)
	}
	if len(enforced) == 0 || !slices.Equal(enforced, sets.Features) {
		t.Errorf("K03 enforces %v, and rules belong to %v", enforced, sets.Features)
	}
}
