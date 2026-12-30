// Tests of the connection between the running unit and an IDM of the customer (K02 LLD part 4, 1).

package main

import (
	"crypto/rand"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// connected returns a configuration in which people sign in at an IDM over K01.
func connected(t *testing.T, issuer, anchor string) string {
	t.Helper()
	return connectedWith(t, issuer, anchor, nil)
}

// connectedWith does the same, with more about the connection.
func connectedWith(t *testing.T, issuer, anchor string, more map[string]any) string {
	t.Helper()
	connection := map[string]any{
		"id": "staff", "issuer": issuer,
		"areas": []map[string]string{
			{"group": "g-works", "area": "works"}, {"group": "g-trade", "area": "trade"},
		},
		"sign_in": map[string]any{
			"client_id": "mycelvion", "trust_anchor": anchor, "allowed_groups": []string{"g-staff"},
		},
	}
	maps.Copy(connection, more)
	text, err := json.Marshal(map[string]any{
		"areas": []string{"trade", "works"}, "connections": []any{connection},
		"clients": []any{map[string]any{
			"name": "k01", "redirects": []string{home}, "scopes": []string{"read:knowledge", "read:model"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestAnIDMRecognisesK02ByItsKeys(t *testing.T) {
	there := idmtest.New(t)
	stage := startWith(t, connected(t, there.Address, there.Anchor))
	connection, ctx := stage.idms[0], servicetest.Run(t)
	stage.wait("the connection to the IDM", func() bool { return connection.State() == nil })

	calls := stage.Client("k01", tokens.Provider(stage.unit.Address()), nil)
	published, err := calls.Call(ctx, "clientKeys", client.Input{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := jose.ParseKeySet(published.Body)
	if err != nil {
		t.Fatal(err)
	}
	redirect := stage.address + callbackPath + "staff"
	there.Register(idmtest.Client{ID: "mycelvion", Redirects: []string{redirect}, Keys: keys})
	there.SignIn(idmtest.Person{Subject: "7f1c", User: "ada"}, 0)

	one := signin.Attempt{State: rand.Text(), Nonce: rand.Text(), Verifier: rand.Text() + rand.Text()}
	address, err := connection.Begin(one)
	if err != nil {
		t.Fatal(err)
	}
	back := idmtest.NewBrowser(t, redirect, there.Way()).Open(address).Query()
	said, err := connection.Complete(ctx, one, signin.Answer{Code: back.Get("code"), Issuer: back.Get("iss")})
	if err != nil || said.Subject.ID != "7f1c" || said.Subject.Issuer != there.Address {
		t.Errorf("the IDM says %+v, %v", said, err)
	}
}

func TestWithoutAnIDMTheUnitWorksAndSaysSo(t *testing.T) {
	there := idmtest.New(t)
	there.Stop()
	stage := startWith(t, connected(t, there.Address, there.Anchor))
	stage.wait("a notice about the IDM", func() bool {
		report := stage.unit.Report()
		return report.Ready && slices.ContainsFunc(report.Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "sign-in over staff") && strings.Contains(notice, "since")
		})
	})
}

func TestWithoutAConnectionThereAreNoClientKeys(t *testing.T) {
	stage := start(t)
	calls := stage.Client("k01", tokens.Provider(stage.unit.Address()), nil)
	published, err := calls.Call(servicetest.Run(t), "clientKeys", client.Input{}, nil)
	if err != nil || string(published.Body) != `{"keys":[]}` {
		t.Errorf("published %+v, %v", published, err)
	}
	if stage.Vault.Used("sign "+clientPurpose) != 0 {
		t.Error("K18 has signed for an IDM that is not there")
	}
}
