// Tests of what people see of their delegations while K14 halts the key of their words (K02 LLD 8).

package main

import (
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

// After a suspected leak the key of the words is halted, and people want to see and end what they have delegated.
func TestAPersonFindsAndEndsTheirDelegationsWhileTheKeyIsHalted(t *testing.T) {
	stage := start(t)
	owner, person := stage.somebody("ada"), stage.somebody("mary")
	agent := owner.atWork("travel-costs", owner.id)
	person.signedIn()
	silent := letting(agent)
	silent.Body.(map[string]any)["reason"] = map[string]string{"code": "travel"}
	if code := person.do("createDelegation", silent, nil); code != "" {
		t.Fatal(code)
	}
	made := person.lets(agent)
	stage.Vault.HaltWrapping("k02.data")
	// Another instance has not used the key yet; this one may go on with it for some minutes.
	elsewhere := *person
	address := stage.another(tokenUnit).Address()
	elsewhere.calls = stage.Client("k01", tokens.Provider(address), stage.source("k01"))
	seen := func() (texts []string) {
		var found []delegations.Delegation
		if code := elsewhere.do("listDelegations", client.Input{}, &found); code != "" {
			t.Fatal(code)
		}
		for _, each := range found {
			texts = append(texts, fmt.Sprint(each.State, " ", each.Withheld, " ", each.Reason.Text))
		}
		return texts
	}
	if found := seen(); !slices.Equal(found, []string{"active false ", "active true "}) {
		t.Errorf("during the halt the person sees %q", found)
	}
	// K18 has given the key a new version by now, and the halt closes only the one before.
	stage.Vault.RenewWrapping("k02.data")
	elsewhere.lets(agent)
	if found := seen(); !slices.Equal(found, []string{"active false ", "active true ", "active false " + words}) {
		t.Errorf("with a new version of the key the person sees %q", found)
	}
	if code := elsewhere.ends(made.ID, "delegator"); code != "" {
		t.Errorf("ended with %q", code)
	}
	stage.Vault.Release()
	if found := elsewhere.reads(made.ID); found != "revoked delegator "+words {
		t.Errorf("after the halt it is %q", found)
	}
	if found := seen(); !slices.Equal(found, []string{"active false ", "active false " + words}) {
		t.Errorf("after the halt the person sees %q", found)
	}
}
