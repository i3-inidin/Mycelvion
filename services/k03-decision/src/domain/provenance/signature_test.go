// Tests of the signature of K03: without a valid one nobody uses a version, and nobody guesses.

package provenance

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// two returns a world with a version in force in the areas sales and support.
func two(t *testing.T) (made *world, sales lifecycle.Version) {
	t.Helper()
	made = newWorld(t)
	sales = made.approved("sales", "sales", 1)
	made.enforce(sales, lifecycle.ToActivate)
	made.enforce(made.approved("desk", "support", 1), lifecycle.ToActivate)
	made.agrees("at first")
	return made, sales
}

func TestAVersionWithoutItsSignatureIsDisputed(t *testing.T) {
	world, sales := two(t)
	for name, signature := range map[string]jsontext.Value{
		"none": nil, "another one": rules(t, "sales", "sales", 2).Signature,
	} {
		changed := sales
		changed.Signature = signature
		world.put(changed)
		found := world.disputes()
		if why := found["sales"]; len(found) != 1 || !errors.Is(why, lifecycle.ErrUnproven) ||
			!strings.Contains(why.Error(), "version 1 of sales: "+ErrSignature.Error()) {
			t.Errorf("%s: disputed are %v", name, found)
		}
		versions, disputed, err := world.history.Proven(t.Context(), "sales", world.inArea)
		if dispute := disputed["sales"]; err != nil || len(versions) != 0 || dispute.Stored != 1 ||
			dispute.Proven != 1 || dispute.Hash != sales.Hash {
			t.Errorf("%s: proven are %v, disputed %+v, %v", name, versions, disputed, err)
		}
		world.put(sales)
		world.agrees("with the right one again")
	}
}

// A switch whose version has no valid signature does not count as one that has ended.
func TestNobodyEndsASwitchToAVersionWithoutSignature(t *testing.T) {
	world, _ := two(t)
	next := world.approved("sales", "sales", 2)
	next.Signature = nil
	world.enforce(next, lifecycle.ToActivate)
	before := len(world.chain)
	if found := world.disputes(); found["sales"] == nil || len(world.chain) != before {
		t.Errorf("disputed are %v, and there are %d more entries", found, len(world.chain)-before)
	}
}

// While K18 is silent nobody knows whether a new signature is valid. One that was valid the last time still is,
// so K18 cannot stop rules that are in use.
func TestWithoutK18OnlyKnownSignaturesCount(t *testing.T) {
	world, _ := two(t)
	world.noKeys = errSilent
	world.agrees("K18 is silent")
	next := world.approved("sales", "sales", 2)
	world.enforce(next, lifecycle.ToActivate)
	found := world.disputes()
	if why := found["sales"]; len(found) != 1 || !errors.Is(why, errSilent) || errors.Is(why, lifecycle.ErrUnproven) {
		t.Errorf("disputed are %v", found)
	}
	for area, expected := range map[wire.Area]error{"sales": errSilent, "support": nil} {
		if _, _, err := world.history.Proven(t.Context(), area, world.inArea); !errors.Is(err, expected) {
			t.Errorf("in the area %s: %v", area, err)
		}
	}
	world.noKeys = nil
	world.agrees("K18 is back")

	world.isLocked = true
	if found := world.disputes(); len(found) != 2 {
		t.Errorf("with a locked key only %v are disputed", found)
	}
	world.noKeys = errSilent
	if why := world.disputes()["sales"]; why == nil {
		t.Error("a signature that was refused counts again while K18 is silent")
	}
}
