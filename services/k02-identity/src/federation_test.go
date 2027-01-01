// Tests of the connection between the running unit and an IDM of the customer (K02 LLD part 4, 1).

package main

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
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
		"audiences": []map[string]any{
			{"name": "k01", "for": []string{"k02", "k09"}}, {"name": "k02", "for": []string{"k03"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// published returns the keys that an IDM reads, as soon as K18 has made them.
func (s *stage) published() jose.KeySet {
	s.t.Helper()
	calls, ctx := s.Client("k01", tokens.Provider(s.unit.Address()), nil), servicetest.Run(s.t)
	var answer *client.Output
	s.wait("the keys by which an IDM recognises K02", func() bool {
		var err error
		answer, err = calls.Call(ctx, "clientKeys", client.Input{}, nil)
		return err == nil
	})
	keys, err := jose.ParseKeySet(answer.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return keys
}

func TestAnIDMRecognisesK02ByItsKeys(t *testing.T) {
	there := idmtest.New(t)
	stage := startWith(t, connected(t, there.Address, there.Anchor))
	connection, ctx := stage.idms[0], servicetest.Run(t)
	stage.wait("the connection to the IDM", func() bool { return connection.State() == nil })
	keys, redirect := stage.published(), stage.address+callbackPath+"staff"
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
	if stage.Vault.Used("create "+clientPurpose) != 0 {
		t.Error("K18 has made a key for an IDM that is not there")
	}
}

func TestK18IsAskedForTheKeyUntilItIsThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := 0
		key := newClientKey(func(ctx context.Context, purpose string) error {
			if call, _ := callctx.From(ctx); call.Purpose != directory.Purpose || purpose != clientPurpose {
				t.Errorf("asks for %s with the purpose %q", purpose, call.Purpose)
			}
			if asked++; asked < 3 {
				return errors.New("K18 does not answer")
			}
			return nil
		})
		if key.State() == nil {
			t.Error("the key is there before anybody has asked for it")
		}
		ctx, end := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- key.Run(ctx) }()
		time.Sleep(keyPause + time.Second)
		if key.State() == nil {
			t.Error("there is no key, and nobody is told")
		}
		key.wait(ctx)
		if asked != 3 {
			t.Errorf("somebody went on after K18 was asked %d times", asked)
		}
		time.Sleep(time.Hour)
		if err := key.State(); err != nil || asked != 3 {
			t.Errorf("asked %d times, %v", asked, err)
		}
		end()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}
